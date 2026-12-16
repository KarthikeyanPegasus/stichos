package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/observability"
	"github.com/sewio/sewio/internal/sendlimit"
)

// BuyerEmailWorker delivers buyer-facing transactional email from the outbox.
// It is independent from staff notification deliveries because buyers are not
// platform users.
type BuyerEmailWorker struct {
	pool          *pgxpool.Pool
	sender        Sender
	storefrontURL string
	interval      time.Duration
}

func NewBuyerEmailWorker(pool *pgxpool.Pool, sender Sender, storefrontURL string) *BuyerEmailWorker {
	return &BuyerEmailWorker{
		pool:          pool,
		sender:        sender,
		storefrontURL: strings.TrimRight(storefrontURL, "/"),
		interval:      20 * time.Second,
	}
}

func (w *BuyerEmailWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "buyer_email")
			err := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("buyer_email", err)
			if err != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "buyer email worker", "correlation_id", corrID, "error", err)
			}
		}
	}
}

func (w *BuyerEmailWorker) ProcessOnce(ctx context.Context) error {
	if w.sender == nil {
		return nil
	}
	ctx, corrID := observability.WorkerContext(ctx, "buyer_email")
	policy := sendlimit.LoadPolicy(ctx, w.pool)
	rows, err := w.pool.Query(ctx, `
		SELECT id, tenant_id, to_email::text, template_key, payload, attempts
		FROM buyer_email_outbox
		WHERE status = 'queued' AND next_attempt_at <= now()
		ORDER BY next_attempt_at LIMIT 50`)
	if err != nil {
		return err
	}
	type dueEmail struct {
		id, tenantID, to, template string
		payload                    []byte
		attempts                   int
	}
	due := []dueEmail{}
	for rows.Next() {
		var item dueEmail
		if err := rows.Scan(&item.id, &item.tenantID, &item.to, &item.template, &item.payload, &item.attempts); err != nil {
			rows.Close()
			return err
		}
		due = append(due, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, item := range due {
		tag, err := w.pool.Exec(ctx, `
			UPDATE buyer_email_outbox
			SET status = 'queued', next_attempt_at = now() + interval '5 minutes',
			    attempts = attempts + 1
			WHERE id = $1 AND status = 'queued' AND next_attempt_at <= now()`, item.id)
		if err != nil || tag.RowsAffected() == 0 {
			continue
		}
		var payload map[string]any
		_ = json.Unmarshal(item.payload, &payload)
		subject, body, err := RenderBuyerEmail(item.template, payload, w.storefrontURL)
		if err != nil {
			_, _ = w.pool.Exec(ctx, `
				UPDATE buyer_email_outbox SET status='failed', last_error=$2 WHERE id=$1`, item.id, err.Error())
			continue
		}
		from := ""
		var fromName, fromEmail string
		if err := w.pool.QueryRow(ctx, `
			SELECT from_name, from_email::text FROM tenant_sender_identities
			WHERE tenant_id=$1 AND status='verified'`, item.tenantID).Scan(&fromName, &fromEmail); err == nil && fromEmail != "" {
			from = fromName + " <" + fromEmail + ">"
		}
		if allowed, limitErr := sendlimit.Acquire(ctx, w.pool, policy.RateLimitPerMinute); limitErr != nil || !allowed {
			if limitErr != nil {
				slog.ErrorContext(ctx, "buyer email send limit check failed", "outbox_id", item.id,
					"correlation_id", corrID, "error", limitErr)
			} else {
				observability.IncCounter("sewio_send_limit_rejections_total", map[string]string{"worker": "buyer_email"}, 1)
			}
			_, _ = w.pool.Exec(ctx, `
				UPDATE buyer_email_outbox
				SET status='queued', attempts=GREATEST(attempts-1,0),
				    next_attempt_at=date_trunc('minute', now()) + interval '1 minute'
				WHERE id=$1`, item.id)
			continue
		}
		if _, err := w.sender.Send(ctx, Message{To: item.to, Subject: subject, Body: body,
			Reference: "buyer-email:" + item.id, From: from}); err != nil {
			if item.attempts+1 >= 5 {
				_, _ = w.pool.Exec(ctx, `
					UPDATE buyer_email_outbox SET status='failed', last_error=$2 WHERE id=$1`, item.id, err.Error())
				observability.IncCounter("sewio_buyer_emails_total", map[string]string{"status": "failed"}, 1)
			} else {
				observability.IncCounter("sewio_buyer_emails_total", map[string]string{"status": "retry"}, 1)
			}
			continue
		}
		_, _ = w.pool.Exec(ctx, `
			UPDATE buyer_email_outbox SET status='sent', sent_at=now(), last_error=NULL WHERE id=$1`, item.id)
		observability.IncCounter("sewio_buyer_emails_total", map[string]string{"status": "sent"}, 1)
	}
	return nil
}

// RenderBuyerEmail renders a plain-text buyer email from a template key.
func RenderBuyerEmail(templateKey string, payload map[string]any, storefrontURL string) (string, string, error) {
	get := func(key string) string {
		value, _ := payload[key].(string)
		return value
	}
	link := storefrontURL + "/" + get("slug")
	switch templateKey {
	case "tenant.subscription_invoice":
		subject := "Sewio subscription invoice " + get("invoice_number")
		body := fmt.Sprintf(`Hello,

Your Sewio subscription invoice %s for %s %s has been issued.

%s

You can download the invoice PDF from Settings → Subscription in your workspace.

Thank you.`, get("invoice_number"), get("currency"), get("amount"), get("description"))
		return subject, body, nil
	case "buyer.password_reset":
		subject := "Reset your password for " + get("supplier")
		body := fmt.Sprintf(`Hello %s,

Use the link below to reset your password for %s. This link expires in 30 minutes.

%s?reset_token=%s

If you did not request this, you can ignore this email.

— %s`,
			get("name"), get("supplier"), link, get("token"), get("supplier"))
		return subject, body, nil
	case "buyer.team_invite":
		subject := "You have been invited to " + get("supplier")
		body := fmt.Sprintf(`Hello,

%s invited you to join their buyer account for %s.

Open the link below and choose a password. The invitation expires in 7 days.

%s?invite_token=%s

— %s`,
			get("invited_by"), get("supplier"), link, get("token"), get("supplier"))
		return subject, body, nil
	case "buyer.order_confirmation":
		subject := "Order confirmation " + get("order_number")
		body := fmt.Sprintf(`Hello,

Thank you for your order with %s.

Order: %s
Order total: Rs. %s
Promised delivery: %s

We will keep you updated as the order moves through production and dispatch.

— %s`,
			get("supplier"), get("order_number"), get("grand_total"),
			get("promised_delivery_date"), get("supplier"))
		return subject, body, nil
	case "tenant.invoice_reminder":
		subject := get("subject")
		if subject == "" {
			subject = "Payment reminder for invoice " + get("invoice_number")
		}
		body := fmt.Sprintf(`Hello %s,

Invoice %s for %s was due on %s and is now %s day(s) overdue.

%s

Please arrange payment or contact us if you need help.

— %s`,
			get("customer_name"), get("invoice_number"), get("amount"), get("due_date"),
			get("days_overdue"), get("message"), get("supplier"))
		return subject, body, nil
	case "tenant.scheduled_export":
		subject := "Scheduled export ready: " + get("dataset")
		body := fmt.Sprintf(`Hello,

Your scheduled %s export is ready.

File: %s
Download: %s

Sign in to Sewio if the download link has expired.

— Sewio`, get("dataset"), get("filename"), get("download_url"))
		return subject, body, nil
	case "buyer.order_status":
		subject := "Order " + get("order_number") + " · " + humanizeBuyerStatus(get("status"))
		body := fmt.Sprintf(`Hello,

The status of order %s with %s is now: %s.

Open your order portal for the full detail:
%s

— %s`,
			get("order_number"), get("supplier"), humanizeBuyerStatus(get("status")), link, get("supplier"))
		return subject, body, nil
	default:
		return "", "", fmt.Errorf("unknown buyer email template %q", templateKey)
	}
}

func humanizeBuyerStatus(value string) string {
	value = strings.ReplaceAll(value, "_", " ")
	if value == "" {
		return "Updated"
	}
	return strings.ToUpper(value[:1]) + value[1:]
}
