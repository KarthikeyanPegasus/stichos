package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/notify"
	"github.com/sewio/sewio/internal/observability"
	"github.com/sewio/sewio/internal/sendlimit"
)

type QueueWorker struct {
	pool     *pgxpool.Pool
	resolver *notify.ProviderResolver
	appURL   string
	interval time.Duration
}

func NewQueueWorker(pool *pgxpool.Pool, resolver *notify.ProviderResolver, appURL string) *QueueWorker {
	return &QueueWorker{pool: pool, resolver: resolver, appURL: appURL, interval: 5 * time.Second}
}

func (w *QueueWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "notification_queue")
			err := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("notification_queue", err)
			if err != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "notification queue worker", "correlation_id", corrID, "error", err)
			}
		}
	}
}

type queueSettings struct {
	RateLimitPerMinute int `json:"rate_limit_per_minute"`
	MaxAttempts        int `json:"max_attempts"`
	BackoffSeconds     int `json:"backoff_seconds"`
	MaxBackoffSeconds  int `json:"max_backoff_seconds"`
}

func loadQueueSettings(ctx context.Context, q querier) queueSettings {
	settings := queueSettings{RateLimitPerMinute: 60, MaxAttempts: 5, BackoffSeconds: 60, MaxBackoffSeconds: 1800}
	var raw []byte
	if err := q.QueryRow(ctx, `SELECT value FROM notification_global_settings WHERE key='delivery'`).Scan(&raw); err == nil {
		_ = json.Unmarshal(raw, &settings)
	}
	if settings.RateLimitPerMinute <= 0 {
		settings.RateLimitPerMinute = 60
	}
	if settings.MaxAttempts <= 0 || settings.MaxAttempts > 20 {
		settings.MaxAttempts = 5
	}
	if settings.BackoffSeconds <= 0 {
		settings.BackoffSeconds = 60
	}
	if settings.MaxBackoffSeconds <= 0 {
		settings.MaxBackoffSeconds = 1800
	}
	return settings
}

type queueRow struct {
	id, tenantID, eventKey, channel, recipientType, destination, subject, htmlBody, textBody string
	templateKey, idempotencyKey                                                              string
	attempts, maxAttempts                                                                    int
	recipientName                                                                            string
}

func (w *QueueWorker) ProcessOnce(ctx context.Context) error {
	ctx, corrID := observability.WorkerContext(ctx, "notification_queue")
	settings := loadQueueSettings(ctx, w.pool)
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	limit := 50
	rows, err := tx.Query(ctx, `
		SELECT id, tenant_id, event_key, COALESCE(template_key,''), channel, recipient_type, recipient_name,
		       destination, subject, html_body, text_body, idempotency_key, attempts, max_attempts
		FROM notification_queue
		WHERE status IN ('queued','processing') AND next_attempt_at <= now() AND channel='email'
		ORDER BY next_attempt_at
		LIMIT $1
		FOR UPDATE SKIP LOCKED`, limit)
	if err != nil {
		return err
	}
	var due []queueRow
	for rows.Next() {
		var r queueRow
		if err := rows.Scan(&r.id, &r.tenantID, &r.eventKey, &r.templateKey, &r.channel, &r.recipientType,
			&r.recipientName, &r.destination, &r.subject, &r.htmlBody, &r.textBody, &r.idempotencyKey,
			&r.attempts, &r.maxAttempts); err != nil {
			rows.Close()
			return err
		}
		due = append(due, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range due {
		if _, err := tx.Exec(ctx, `
			UPDATE notification_queue
			SET status='processing', attempts=attempts+1, locked_at=now(),
			    next_attempt_at=now()+interval '5 minutes', updated_at=now()
			WHERE id=$1`, due[i].id); err != nil {
			return err
		}
		due[i].attempts++
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	w.observeQueueDepth(ctx)
	if len(due) > 0 {
		slog.InfoContext(ctx, "notification queue batch", "worker", "notification_queue",
			"correlation_id", corrID, "due", len(due), "rate_limit_per_minute", settings.RateLimitPerMinute)
	}

	for _, item := range due {
		itemCtx := observability.WithCorrelationID(ctx, corrID)
		w.processItem(itemCtx, item, settings)
	}
	return nil
}

func (w *QueueWorker) observeQueueDepth(ctx context.Context) {
	rows, err := w.pool.Query(ctx, `
		SELECT channel, status, count(*) FROM notification_queue GROUP BY channel, status`)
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
		observability.SetGauge("sewio_notification_queue_depth",
			map[string]string{"channel": channel, "status": status}, float64(count))
	}
}

func truncateError(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if len(text) > 500 {
		text = text[:500]
	}
	return text
}

func validEmail(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 254 || strings.ContainsAny(value, " \t\r\n<>,;") {
		return false
	}
	if _, err := mail.ParseAddress(value); err != nil {
		return false
	}
	at := strings.LastIndex(value, "@")
	return at > 0 && at < len(value)-1
}

func (w *QueueWorker) recordAttempt(ctx context.Context, item queueRow, status, provider, messageID, code, detail string) {
	_, err := w.pool.Exec(ctx, `
		INSERT INTO notification_queue_attempts
			(queue_id, attempt, status, provider, provider_message_id, error_code, error_detail_redacted)
		VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),NULLIF($7,''))`,
		item.id, item.attempts, status, provider, messageID, code, detail)
	if err == nil {
		labels := map[string]string{"channel": item.channel, "status": status}
		if code != "" {
			labels["error_code"] = code
		}
		observability.IncCounter("sewio_notification_queue_attempts_total", labels, 1)
	}
}

func (w *QueueWorker) markDeadLetter(ctx context.Context, item queueRow, code, detail string) {
	_, _ = w.pool.Exec(ctx, `
		UPDATE notification_queue
		SET status='dead_letter', last_error=$2, updated_at=now()
		WHERE id=$1`, item.id, detail)
	w.recordAttempt(ctx, item, "dead_letter", item.channel, "", code, detail)
}

func (w *QueueWorker) processItem(ctx context.Context, item queueRow, settings queueSettings) {
	if !validEmail(item.destination) {
		w.markDeadLetter(ctx, item, "invalid_destination", "Recipient email address is invalid")
		return
	}
	var suppressed int
	if err := w.pool.QueryRow(ctx, `
		SELECT count(*) FROM notification_suppressions
		WHERE lower(email::text)=lower($1) AND (tenant_id IS NULL OR tenant_id=$2)`,
		item.destination, item.tenantID).Scan(&suppressed); err == nil && suppressed > 0 {
		_, _ = w.pool.Exec(ctx, `
			UPDATE notification_queue SET status='cancelled', last_error='recipient_suppressed', updated_at=now()
			WHERE id=$1`, item.id)
		w.recordAttempt(ctx, item, "suppressed", item.channel, "", "recipient_suppressed", "Recipient is on the suppression list")
		return
	}
	var sender notify.Sender
	if w.resolver != nil {
		sender = w.resolver.Sender(ctx, item.tenantID, item.channel)
	}
	if sender == nil {
		detail := "email provider is not configured"
		if item.attempts >= settings.MaxAttempts {
			w.markDeadLetter(ctx, item, "provider_not_configured", detail)
			return
		}
		w.scheduleRetry(ctx, item, settings, "provider_not_configured", detail)
		return
	}
	allowed, limitErr := sendlimit.Acquire(ctx, w.pool, settings.RateLimitPerMinute)
	if limitErr != nil {
		slog.ErrorContext(ctx, "notification send limit check failed", "queue_id", item.id,
			"correlation_id", observability.CorrelationID(ctx), "error", limitErr)
		w.scheduleRateLimited(ctx, item)
		return
	}
	if !allowed {
		observability.IncCounter("sewio_send_limit_rejections_total", map[string]string{"worker": "notification_queue"}, 1)
		w.scheduleRateLimited(ctx, item)
		return
	}
	sendCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	messageID, err := sender.Send(sendCtx, notify.Message{
		To: item.destination, Subject: item.subject, Body: item.textBody, HTMLBody: item.htmlBody,
		Reference: item.idempotencyKey,
	})
	cancel()
	if err != nil {
		detail := truncateError(err)
		if notify.IsPermanent(err) {
			w.markDeadLetter(ctx, item, "permanent_failure", detail)
			return
		}
		if item.attempts >= settings.MaxAttempts {
			w.markDeadLetter(ctx, item, "max_attempts_exceeded", detail)
			return
		}
		w.scheduleRetry(ctx, item, settings, "delivery_retry", detail)
		return
	}
	if _, err := w.pool.Exec(ctx, `
		UPDATE notification_queue
		SET status='sent', provider=$2, provider_message_id=$3, sent_at=now(), last_error=NULL, updated_at=now()
		WHERE id=$1`, item.id, sender.Channel(), messageID); err != nil {
		slog.Error("record notification queue success", "queue_id", item.id, "error", err)
		return
	}
	w.recordAttempt(ctx, item, "sent", sender.Channel(), messageID, "", "")
}

func (w *QueueWorker) scheduleRateLimited(ctx context.Context, item queueRow) {
	_, err := w.pool.Exec(ctx, `
		UPDATE notification_queue
		SET status='queued', attempts=GREATEST(attempts-1,0),
		    next_attempt_at=date_trunc('minute', now()) + interval '1 minute',
		    last_error='rate_limited', locked_at=NULL, updated_at=now()
		WHERE id=$1`, item.id)
	if err != nil {
		slog.ErrorContext(ctx, "reschedule rate-limited notification", "queue_id", item.id,
			"correlation_id", observability.CorrelationID(ctx), "error", err)
	}
	w.recordAttempt(ctx, item, "rate_limited", item.channel, "", "rate_limited", "Global email rate limit reached")
}

func (w *QueueWorker) scheduleRetry(ctx context.Context, item queueRow, settings queueSettings, code, detail string) {
	backoff := settings.BackoffSeconds
	for i := 1; i < item.attempts; i++ {
		backoff *= 2
		if backoff >= settings.MaxBackoffSeconds {
			backoff = settings.MaxBackoffSeconds
			break
		}
	}
	if backoff <= 0 {
		backoff = settings.BackoffSeconds
	}
	if backoff > settings.MaxBackoffSeconds {
		backoff = settings.MaxBackoffSeconds
	}
	_, err := w.pool.Exec(ctx, `
		UPDATE notification_queue
		SET status='queued', next_attempt_at=now()+make_interval(secs => $2),
		    last_error=$3, locked_at=NULL, updated_at=now()
		WHERE id=$1`, item.id, backoff, detail)
	if err != nil {
		slog.Error("schedule notification retry", "queue_id", item.id, "error", err)
	}
	w.recordAttempt(ctx, item, "retry", item.channel, "", code, detail)
}

// LoadTemplateForEvent resolves the active global template and optional
// organization override. Protected templates never accept org overrides.
func LoadTemplateForEvent(ctx context.Context, q querier, tenantID, eventKey string, def EventDef, res Resolution) (Template, error) {
	key := res.TemplateKey
	if key == "" {
		key = def.DefaultTemplateKey
	}
	if key == "" {
		key = "generic_update"
	}
	tpl, err := loadTemplateByKey(ctx, q, key)
	if err == pgx.ErrNoRows || (err == nil && !tpl.IsActive) {
		if def.DefaultTemplateKey != "" && def.DefaultTemplateKey != key {
			tpl, err = loadTemplateByKey(ctx, q, def.DefaultTemplateKey)
		}
		if err != nil || !tpl.IsActive {
			tpl, err = loadTemplateByKey(ctx, q, "generic_update")
		}
	}
	if err != nil {
		return Template{}, err
	}
	if def.OrgCustomizable && tpl.Customizable && !tpl.IsProtected {
		var subject, htmlBody, textBody string
		err := q.QueryRow(ctx, `
			SELECT subject, html_body, text_body FROM organization_notification_templates
			WHERE tenant_id=$1 AND event_key=$2`, tenantID, eventKey).Scan(&subject, &htmlBody, &textBody)
		if err == nil {
			override := tpl
			override.Subject, override.HTMLBody, override.TextBody = subject, htmlBody, textBody
			if ValidateTemplate(override.Subject, override.HTMLBody, override.TextBody) == nil {
				tpl = override
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return Template{}, err
		}
	}
	return tpl, nil
}

func loadTemplateByKey(ctx context.Context, q querier, key string) (Template, error) {
	var tpl Template
	err := q.QueryRow(ctx, `
		SELECT key, name, subject, html_body, text_body, is_active, is_protected, customizable, current_version
		FROM notification_templates WHERE key=$1`, key).
		Scan(&tpl.Key, &tpl.Name, &tpl.Subject, &tpl.HTMLBody, &tpl.TextBody, &tpl.IsActive,
			&tpl.IsProtected, &tpl.Customizable, &tpl.CurrentVersion)
	return tpl, err
}

func safeTemplateError(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("template render failed: %v", err)
}
