// Package webhooks fans out tenant outbox events to subscribed HTTP endpoints
// with HMAC signing, retries and a delivery log.
package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/observability"

	"github.com/sewio/sewio/internal/secrets"
)

type Worker struct {
	pool     *pgxpool.Pool
	sealer   *secrets.Sealer
	interval time.Duration
}

func NewWorker(pool *pgxpool.Pool, sealer *secrets.Sealer) *Worker {
	return &Worker{pool: pool, sealer: sealer, interval: 30 * time.Second}
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "webhooks")
			werr := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("webhooks", werr)
			if werr != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "webhook worker", "correlation_id", corrID, "error", werr)
			}
		}
	}
}

func (w *Worker) ProcessOnce(ctx context.Context) error {
	if _, err := w.pool.Exec(ctx, `
		INSERT INTO webhook_deliveries
			(tenant_id, subscription_id, event_id, event_key, payload, status, next_attempt_at)
		SELECT e.tenant_id, s.id, e.id, e.event_key, e.payload, 'pending', now()
		FROM outbox_events e
		JOIN webhook_subscriptions s ON s.tenant_id=e.tenant_id AND s.enabled
		WHERE e.occurred_at > now() - interval '7 days'
		  AND (jsonb_array_length(s.event_keys) = 0 OR s.event_keys ? e.event_key)
		ON CONFLICT (subscription_id, event_id) DO NOTHING`); err != nil {
		return err
	}
	return w.deliver(ctx)
}

func (w *Worker) deliver(ctx context.Context) error {
	rows, err := w.pool.Query(ctx, `
		SELECT d.id, d.event_key, d.payload, d.attempts, s.url, s.secret_sealed, s.id
		FROM webhook_deliveries d
		JOIN webhook_subscriptions s ON s.id=d.subscription_id AND s.tenant_id=d.tenant_id
		WHERE d.status='pending' AND d.next_attempt_at <= now()
		ORDER BY d.next_attempt_at LIMIT 50`)
	if err != nil {
		return err
	}
	type due struct {
		id, eventKey, url, secretSealed, subscriptionID string
		payload                                         []byte
		attempts                                        int
	}
	items := []due{}
	for rows.Next() {
		var item due
		if err := rows.Scan(&item.id, &item.eventKey, &item.payload, &item.attempts,
			&item.url, &item.secretSealed, &item.subscriptionID); err != nil {
			rows.Close()
			return err
		}
		items = append(items, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range items {
		secret := item.secretSealed
		if w.sealer != nil {
			if plain, err := w.sealer.Open([]byte(item.secretSealed)); err == nil {
				secret = string(plain)
			}
		}
		body, _ := json.Marshal(map[string]any{
			"id": item.id, "event": item.eventKey, "data": json.RawMessage(item.payload),
			"delivered_at": time.Now().UTC(),
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, item.url, bytes.NewReader(body))
		if err != nil {
			w.markFailure(ctx, item.id, item.subscriptionID, item.attempts, err.Error(), 0)
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Sewio-Event", item.eventKey)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		req.Header.Set("X-Sewio-Signature", hex.EncodeToString(mac.Sum(nil)))
		resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
		if err != nil {
			w.markFailure(ctx, item.id, item.subscriptionID, item.attempts, err.Error(), 0)
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			w.markFailure(ctx, item.id, item.subscriptionID, item.attempts,
				fmt.Sprintf("endpoint returned %d", resp.StatusCode), resp.StatusCode)
			continue
		}
		_, _ = w.pool.Exec(ctx, `
			UPDATE webhook_deliveries SET status='delivered', attempts=attempts+1,
			       response_status=$2, delivered_at=now(), last_error=NULL
			WHERE id=$1`, item.id, resp.StatusCode)
		_, _ = w.pool.Exec(ctx, `
			UPDATE webhook_subscriptions SET last_status='delivered', failure_count=0,
			       last_attempt_at=now(), updated_at=now() WHERE id=$1`, item.subscriptionID)
	}
	return nil
}

func (w *Worker) markFailure(ctx context.Context, id, subscriptionID string, attempts int, message string, status int) {
	next := time.Now().Add(time.Duration(1<<uint(attempts)) * time.Minute)
	if attempts+1 >= 5 {
		_, _ = w.pool.Exec(ctx, `
			UPDATE webhook_deliveries SET status='failed', attempts=attempts+1,
			       response_status=NULLIF($2,0), last_error=$3
			WHERE id=$1`, id, status, message)
	} else {
		_, _ = w.pool.Exec(ctx, `
			UPDATE webhook_deliveries SET attempts=attempts+1, response_status=NULLIF($2,0),
			       last_error=$3, next_attempt_at=$4
			WHERE id=$1`, id, status, message, next)
	}
	_, _ = w.pool.Exec(ctx, `
		UPDATE webhook_subscriptions SET last_status='failed', failure_count=failure_count+1,
		       last_attempt_at=now(), updated_at=now() WHERE id=$1`, subscriptionID)
}
