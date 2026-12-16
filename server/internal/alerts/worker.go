// Package alerts evaluates audit-based alert rules and emits alert events and
// signed webhook notifications for external SIEM or paging systems.
package alerts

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
)

type Worker struct {
	pool       *pgxpool.Pool
	webhookURL string
	webhookKey string
	interval   time.Duration
}

func NewWorker(pool *pgxpool.Pool, webhookURL, webhookKey string) *Worker {
	return &Worker{pool: pool, webhookURL: webhookURL, webhookKey: webhookKey, interval: 2 * time.Minute}
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "alerts")
			werr := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("alerts", werr)
			if werr != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "alert worker", "correlation_id", corrID, "error", werr)
			}
		}
	}
}

type rule struct {
	Key, Name, Description, Action, Severity string
	Threshold, WindowMinutes                 int
}

type alert struct {
	ID, Key, Severity, Title, Body string
	CreatedAt                      time.Time
}

func (w *Worker) ProcessOnce(ctx context.Context) error {
	rows, err := w.pool.Query(ctx, `
		SELECT key, name, description, event_action, threshold, window_minutes, severity
		FROM alert_rules WHERE enabled`)
	if err != nil {
		return err
	}
	rules := []rule{}
	for rows.Next() {
		var r rule
		if err := rows.Scan(&r.Key, &r.Name, &r.Description, &r.Action, &r.Threshold,
			&r.WindowMinutes, &r.Severity); err != nil {
			rows.Close()
			return err
		}
		rules = append(rules, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range rules {
		if err := w.evaluate(ctx, r); err != nil {
			return err
		}
	}
	return nil
}

func (w *Worker) evaluate(ctx context.Context, r rule) error {
	window := fmt.Sprintf("%d minutes", r.WindowMinutes)
	var count int
	if err := w.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs
		WHERE action=$1 AND created_at > now() - $2::interval`, r.Action, window).Scan(&count); err != nil {
		return err
	}
	if count < r.Threshold {
		return nil
	}
	var existing int
	if err := w.pool.QueryRow(ctx, `
		SELECT count(*) FROM alert_events
		WHERE rule_key=$1 AND created_at > now() - $2::interval`, r.Key, window).Scan(&existing); err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}
	payload, _ := json.Marshal(map[string]any{"rule": r.Key, "action": r.Action,
		"count": count, "threshold": r.Threshold, "window_minutes": r.WindowMinutes})
	var alertID string
	var createdAt time.Time
	if err := w.pool.QueryRow(ctx, `
		INSERT INTO alert_events (rule_key, severity, title, body, payload)
		VALUES ($1,$2,$3,$4,$5) RETURNING id, created_at`,
		r.Key, r.Severity, r.Name,
		fmt.Sprintf("%d matching events in the last %d minutes (threshold %d).", count, r.WindowMinutes, r.Threshold),
		payload).Scan(&alertID, &createdAt); err != nil {
		return err
	}
	_, _ = w.pool.Exec(ctx, `
		INSERT INTO audit_logs (action, entity_type, entity_id, after_json)
		VALUES ('alert.created','alert_event',$1,$2)`, alertID, payload)
	if w.webhookURL != "" {
		if err := w.sendWebhook(ctx, alert{ID: alertID, Key: r.Key, Severity: r.Severity,
			Title: r.Name, Body: fmt.Sprintf("%d events in %d minutes", count, r.WindowMinutes),
			CreatedAt: createdAt}); err != nil {
			slog.Warn("alert webhook failed", "alert", alertID, "error", err)
		}
	}
	return nil
}

func (w *Worker) sendWebhook(ctx context.Context, a alert) error {
	body, _ := json.Marshal(map[string]any{"id": a.ID, "rule": a.Key, "severity": a.Severity,
		"title": a.Title, "body": a.Body, "created_at": a.CreatedAt})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.webhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if w.webhookKey != "" {
		mac := hmac.New(sha256.New, []byte(w.webhookKey))
		mac.Write(body)
		req.Header.Set("X-Sewio-Signature", hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned %d", resp.StatusCode)
	}
	return nil
}
