package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/observability"
	"github.com/sewio/sewio/internal/secrets"
	"github.com/sewio/sewio/internal/sendlimit"
)

type DeliveryWorker struct {
	pool        *pgxpool.Pool
	senders     map[string]Sender
	sealer      *secrets.Sealer
	resolver    *ProviderResolver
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

// WithResolver uses Super Admin provider configuration before the static
// environment sender map while preserving tenant integrations for SMS/WhatsApp.
func (w *DeliveryWorker) WithResolver(resolver *ProviderResolver) *DeliveryWorker {
	w.resolver = resolver
	return w
}

func (w *DeliveryWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "notification_delivery")
			err := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("notification_delivery", err)
			if err != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "notification delivery worker", "correlation_id", corrID, "error", err)
			}
		}
	}
}

type deliveryRow struct {
	id, tenantID, notificationID, recipientUserID, channel, destination, idempotencyKey string
	attempts                                                                            int
	title, body                                                                         string
	renderedSubject, renderedHTML, renderedText                                         *string
}

func (w *DeliveryWorker) ProcessOnce(ctx context.Context) error {
	ctx, corrID := observability.WorkerContext(ctx, "notification_delivery")
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	rows, err := tx.Query(ctx, `
		SELECT d.id, d.tenant_id, d.notification_id, d.recipient_user_id, d.channel,
		       d.destination_ref, d.idempotency_key, d.attempts, n.title, n.body,
		       d.rendered_subject, d.rendered_html, d.rendered_text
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
			&d.channel, &d.destination, &d.idempotencyKey, &d.attempts, &d.title, &d.body,
			&d.renderedSubject, &d.renderedHTML, &d.renderedText); err != nil {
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
	policy := sendlimit.LoadPolicy(ctx, w.pool)
	w.observeDeliveryDepth(ctx)
	if len(due) > 0 {
		slog.InfoContext(ctx, "notification delivery batch", "worker", "notification_delivery",
			"correlation_id", corrID, "due", len(due), "rate_limit_per_minute", policy.RateLimitPerMinute)
	}

	for _, d := range due {
		sender := w.senderFor(ctx, d)
		if sender == nil {
			_ = w.fail(ctx, d, "provider_not_configured", fmt.Errorf("%s provider is not configured", d.channel))
			continue
		}
		if d.channel == "email" {
			allowed, limitErr := sendlimit.Acquire(ctx, w.pool, policy.RateLimitPerMinute)
			if limitErr != nil {
				slog.ErrorContext(ctx, "notification delivery send limit check failed", "delivery_id", d.id,
					"correlation_id", corrID, "error", limitErr)
				w.rateLimited(ctx, d)
				continue
			}
			if !allowed {
				observability.IncCounter("sewio_send_limit_rejections_total", map[string]string{"worker": "notification_delivery"}, 1)
				w.rateLimited(ctx, d)
				continue
			}
		}
		subject := d.title
		if d.renderedSubject != nil && *d.renderedSubject != "" {
			subject = *d.renderedSubject
		}
		body := d.body
		htmlBody := ""
		if d.renderedHTML != nil && *d.renderedHTML != "" {
			htmlBody = *d.renderedHTML
		}
		if d.renderedText != nil && *d.renderedText != "" {
			body = *d.renderedText
		}
		sendCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		messageID, err := sender.Send(sendCtx, Message{
			To: d.destination, Subject: subject, Body: body, HTMLBody: htmlBody, Reference: d.idempotencyKey,
		})
		cancel()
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
		_, _ = w.pool.Exec(ctx, `
			INSERT INTO notification_delivery_attempts
				(delivery_id, attempt, status, provider, provider_message_id)
			VALUES ($1,$2,'sent',$3,$4)`, d.id, d.attempts+1, sender.Channel(), messageID)
		observability.IncCounter("sewio_notification_deliveries_total",
			map[string]string{"channel": d.channel, "provider": sender.Channel(), "status": "sent"}, 1)
	}
	return nil
}

func (w *DeliveryWorker) observeDeliveryDepth(ctx context.Context) {
	rows, err := w.pool.Query(ctx, `
		SELECT channel, status, count(*) FROM notification_deliveries GROUP BY channel, status`)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var channel, status string
		var count int
		if err := rows.Scan(&channel, &status, &count); err != nil {
			return
		}
		observability.SetGauge("sewio_notification_delivery_depth",
			map[string]string{"channel": channel, "status": status}, float64(count))
	}
}

func (w *DeliveryWorker) rateLimited(ctx context.Context, d deliveryRow) {
	if _, err := w.pool.Exec(ctx, `
		UPDATE notification_deliveries
		SET status='queued', attempts=GREATEST(attempts-1,0),
		    next_attempt_at=date_trunc('minute', now()) + interval '1 minute',
		    error_code='rate_limited', error_detail_redacted='Global email rate limit reached', updated_at=now()
		WHERE id=$1`, d.id); err != nil {
		slog.ErrorContext(ctx, "reschedule rate-limited delivery", "delivery_id", d.id,
			"correlation_id", observability.CorrelationID(ctx), "error", err)
		return
	}
	_, _ = w.pool.Exec(ctx, `
		INSERT INTO notification_delivery_attempts
			(delivery_id, attempt, status, provider, error_code, error_detail_redacted)
		VALUES ($1,$2,'rate_limited',$3,'rate_limited','Global email rate limit reached')`,
		d.id, d.attempts+1, d.channel)
	observability.IncCounter("sewio_notification_deliveries_total",
		map[string]string{"channel": d.channel, "provider": "", "status": "rate_limited"}, 1)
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
	if w.resolver != nil {
		if sender := w.resolver.Sender(ctx, d.tenantID, d.channel); sender != nil {
			return sender
		}
		// A resolver is authoritative when configured: do not bypass disabled
		// provider configuration through the process fallback.
		if w.resolver.Pool != nil {
			var count int
			if err := w.resolver.Pool.QueryRow(ctx, `SELECT count(*) FROM notification_provider_configs`).Scan(&count); err == nil && count > 0 {
				return nil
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
	code := "delivery_retry"
	if IsPermanent(sendErr) || attempts >= w.maxAttempts {
		code = "delivery_failed"
		if IsPermanent(sendErr) {
			code = "permanent_failure"
		}
		_, err := w.pool.Exec(ctx, `
			UPDATE notification_deliveries
			SET status='failed', error_code=$2, error_detail_redacted=$3, updated_at=now()
			WHERE id=$1`, d.id, code, detail)
		if err == nil {
			_, _ = w.pool.Exec(ctx, `
				INSERT INTO notification_delivery_attempts
					(delivery_id, attempt, status, provider, error_code, error_detail_redacted)
				VALUES ($1,$2,'failed',$3,$4,$5)`, d.id, attempts, d.channel, code, detail)
			observability.IncCounter("sewio_notification_deliveries_total",
				map[string]string{"channel": d.channel, "provider": "", "status": "failed", "error_code": code}, 1)
		}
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
	if err == nil {
		_, _ = w.pool.Exec(ctx, `
			INSERT INTO notification_delivery_attempts
				(delivery_id, attempt, status, provider, error_code, error_detail_redacted)
			VALUES ($1,$2,'retry',$3,'delivery_retry',$4)`, d.id, attempts, d.channel, detail)
		observability.IncCounter("sewio_notification_deliveries_total",
			map[string]string{"channel": d.channel, "provider": "", "status": "retry"}, 1)
	}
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
	if err == nil {
		_, _ = w.pool.Exec(ctx, `
			INSERT INTO notification_delivery_attempts
				(delivery_id, attempt, status, provider, error_code, error_detail_redacted)
			VALUES ($1,$2,'failed',$3,$4,$5)`, d.id, d.attempts+1, d.channel, code, detail)
		observability.IncCounter("sewio_notification_deliveries_total",
			map[string]string{"channel": d.channel, "provider": "", "status": "failed", "error_code": code}, 1)
	}
	return err
}
