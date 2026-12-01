package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/secrets"
)

type DeliveryWorker struct {
	pool        *pgxpool.Pool
	senders     map[string]Sender
	sealer      *secrets.Sealer
	maxAttempts int
	interval    time.Duration
}

func NewDeliveryWorker(pool *pgxpool.Pool, senders map[string]Sender, sealers ...*secrets.Sealer) *DeliveryWorker {
	var sealer *secrets.Sealer
	if len(sealers) > 0 {
		sealer = sealers[0]
	}
	return &DeliveryWorker{pool: pool, senders: senders, sealer: sealer, maxAttempts: 5, interval: 10 * time.Second}
}

func (w *DeliveryWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.ProcessOnce(ctx); err != nil && ctx.Err() == nil {
				slog.Error("notification delivery worker", "error", err)
			}
		}
	}
}

type deliveryRow struct {
	id, tenantID, notificationID, recipientUserID, channel, destination, idempotencyKey string
	attempts                                                                            int
	title, body                                                                         string
}

func (w *DeliveryWorker) ProcessOnce(ctx context.Context) error {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	rows, err := tx.Query(ctx, `
		SELECT d.id, d.tenant_id, d.notification_id, d.recipient_user_id, d.channel,
		       d.destination_ref, d.idempotency_key, d.attempts, n.title, n.body
		FROM notification_deliveries d
		JOIN notifications n ON n.id = d.notification_id AND n.tenant_id = d.tenant_id
		WHERE d.status IN ('queued','processing') AND d.next_attempt_at <= now()
		ORDER BY d.next_attempt_at
		LIMIT 50
		FOR UPDATE OF d SKIP LOCKED`)
	if err != nil {
		return err
	}
	var due []deliveryRow
	for rows.Next() {
		var d deliveryRow
		if err := rows.Scan(&d.id, &d.tenantID, &d.notificationID, &d.recipientUserID,
			&d.channel, &d.destination, &d.idempotencyKey, &d.attempts, &d.title, &d.body); err != nil {
			rows.Close()
			return err
		}
		due = append(due, d)
	}
	rows.Close()
	if len(due) == 0 {
		return tx.Commit(ctx)
	}
	for _, d := range due {
		if _, err := tx.Exec(ctx, `
			UPDATE notification_deliveries
			SET status='processing', attempts=attempts+1, next_attempt_at=now()+interval '5 minutes', updated_at=now()
			WHERE id=$1`, d.id); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	for _, d := range due {
		sender := w.senderFor(ctx, d)
		if sender == nil {
			_ = w.fail(ctx, d, "provider_not_configured", fmt.Errorf("%s provider is not configured", d.channel))
			continue
		}
		messageID, err := sender.Send(ctx, Message{
			To: d.destination, Subject: d.title, Body: d.body, Reference: d.idempotencyKey,
		})
		if err != nil {
			_ = w.retry(ctx, d, err)
			continue
		}
		if _, err := w.pool.Exec(ctx, `
			UPDATE notification_deliveries
			SET status='sent', provider=$2, provider_message_id=$3, sent_at=now(),
			    error_code=NULL, error_detail_redacted=NULL, updated_at=now()
			WHERE id=$1`, d.id, sender.Channel(), messageID); err != nil {
			return err
		}
	}
	return nil
}

func (w *DeliveryWorker) senderFor(ctx context.Context, d deliveryRow) Sender {
	provider := ""
	switch d.channel {
	case "whatsapp":
		provider = "whatsapp"
	case "webhook", "sms":
		provider = "webhook"
	}
	if provider != "" {
		var raw []byte
		err := w.pool.QueryRow(ctx, `
			SELECT config FROM tenant_integrations
			WHERE tenant_id=$1 AND category='notification' AND provider=$2 AND enabled`,
			d.tenantID, provider).Scan(&raw)
		if err == nil {
			plain, openErr := w.sealer.Open(raw)
			if openErr != nil {
				slog.Warn("notification integration credentials could not be decrypted", "tenant", d.tenantID, "provider", provider, "error", openErr)
				return nil
			}
			var config map[string]any
			_ = json.Unmarshal(plain, &config)
			get := func(key string) string {
				value, _ := config[key].(string)
				return value
			}
			if provider == "whatsapp" {
				if get("phone_number_id") != "" && get("access_token") != "" {
					return NewWhatsAppCloud(get("phone_number_id"), get("access_token"), get("api_version"))
				}
			}
			if provider == "webhook" && get("url") != "" {
				return NewWebhook(d.channel, get("url"), get("secret"))
			}
		}
	}
	if sender, ok := w.senders[d.channel]; ok {
		return sender
	}
	return nil
}

func (w *DeliveryWorker) retry(ctx context.Context, d deliveryRow, sendErr error) error {
	attempts := d.attempts + 1
	detail := sendErr.Error()
	if len(detail) > 500 {
		detail = detail[:500]
	}
	if attempts >= w.maxAttempts {
		_, err := w.pool.Exec(ctx, `
			UPDATE notification_deliveries
			SET status='failed', error_code='delivery_failed', error_detail_redacted=$2, updated_at=now()
			WHERE id=$1`, d.id, detail)
		return err
	}
	backoff := time.Minute << uint(attempts)
	if backoff > 30*time.Minute {
		backoff = 30 * time.Minute
	}
	_, err := w.pool.Exec(ctx, `
		UPDATE notification_deliveries
		SET status='queued', next_attempt_at=now()+$2::interval,
		    error_code='delivery_retry', error_detail_redacted=$3, updated_at=now()
		WHERE id=$1`, d.id, fmt.Sprintf("%d seconds", int(backoff.Seconds())), detail)
	return err
}

func (w *DeliveryWorker) fail(ctx context.Context, d deliveryRow, code string, sendErr error) error {
	detail := sendErr.Error()
	if len(detail) > 500 {
		detail = detail[:500]
	}
	_, err := w.pool.Exec(ctx, `
		UPDATE notification_deliveries
		SET status='failed', error_code=$2, error_detail_redacted=$3, updated_at=now()
		WHERE id=$1`, d.id, code, detail)
	return err
}
