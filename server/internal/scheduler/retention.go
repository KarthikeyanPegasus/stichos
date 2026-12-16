package scheduler

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/observability"
)

// RetentionWorker removes operational records that are no longer needed,
// keeping the database bounded without touching business or statutory data.
type RetentionWorker struct {
	pool     *pgxpool.Pool
	interval time.Duration
}

func NewRetentionWorker(pool *pgxpool.Pool) *RetentionWorker {
	return &RetentionWorker{pool: pool, interval: 6 * time.Hour}
}

func (w *RetentionWorker) Run(ctx context.Context) {
	// Run once at startup, then on a slow cadence.
	cycleCtx, corrID := observability.WorkerContext(ctx, "retention")
	werr := w.ProcessOnce(cycleCtx)
	observability.RecordWorkerRun("retention", werr)
	if werr != nil && ctx.Err() == nil {
		slog.ErrorContext(cycleCtx, "retention worker", "correlation_id", corrID, "error", werr)
	}
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "retention")
			werr := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("retention", werr)
			if werr != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "retention worker", "correlation_id", corrID, "error", werr)
			}
		}
	}
}

// ProcessOnce applies the retention policy. Every statement is idempotent.
func (w *RetentionWorker) ProcessOnce(ctx context.Context) error {
	held := map[string]bool{}
	rows, err := w.pool.Query(ctx, `SELECT DISTINCT scope FROM legal_holds WHERE status='active'`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var scope string
		if err := rows.Scan(&scope); err != nil {
			rows.Close()
			return err
		}
		held[scope] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if held["tenant"] {
		slog.Info("retention skipped: tenant-wide legal hold active")
		return nil
	}
	type retentionStatement struct {
		name  string
		scope string
		sql   string
		args  []any
	}
	statements := []retentionStatement{
		{
			"staff sessions", "sessions",
			`DELETE FROM sessions
			 WHERE expires_at < now() - INTERVAL '30 days'
			    OR (revoked_at IS NOT NULL AND revoked_at < now() - INTERVAL '30 days')`, nil,
		},
		{
			"buyer sessions", "sessions",
			`DELETE FROM customer_sessions
			 WHERE expires_at < now() - INTERVAL '30 days'
			    OR (revoked_at IS NOT NULL AND revoked_at < now() - INTERVAL '30 days')`, nil,
		},
		{
			"portal sessions", "sessions",
			`DELETE FROM portal_sessions
			 WHERE expires_at < now() - INTERVAL '30 days'
			    OR (revoked_at IS NOT NULL AND revoked_at < now() - INTERVAL '30 days')`, nil,
		},
		{
			"password resets", "sessions",
			`DELETE FROM customer_password_resets
			 WHERE used_at IS NOT NULL OR expires_at < now() - INTERVAL '7 days'`, nil,
		},
		{
			// Keep notifications that have delivery records: deleting them would
			// cascade-delete delivery and attempt history.
			"read notifications", "notifications",
			`DELETE FROM notifications n
			 WHERE n.read_at IS NOT NULL AND n.created_at < now() - INTERVAL '90 days'
			   AND NOT EXISTS (SELECT 1 FROM notification_deliveries d WHERE d.notification_id = n.id)`, nil,
		},
		{
			"hidden email-only notifications without delivery", "notifications",
			`DELETE FROM notifications n
			 WHERE n.delivered_in_app = FALSE AND n.created_at < now() - INTERVAL '90 days'
			   AND NOT EXISTS (SELECT 1 FROM notification_deliveries d WHERE d.notification_id = n.id)`, nil,
		},
		{
			"old audit logs", "audit",
			`DELETE FROM audit_logs
			 WHERE created_at < now() - INTERVAL '730 days'`, nil,
		},
	}
	var crmReady bool
	if err := w.pool.QueryRow(ctx, `
		SELECT to_regclass('public.crm_email_events') IS NOT NULL
		   AND to_regclass('public.crm_email_clicks') IS NOT NULL
		   AND to_regclass('public.crm_settings') IS NOT NULL`).Scan(&crmReady); err == nil && crmReady {
		eventDays := w.crmRetentionDays(ctx, "crm_event_retention_days", 180)
		linkGraceDays := w.crmRetentionDays(ctx, "crm_tracking_link_grace_days", 30)
		webhookDays := w.crmRetentionDays(ctx, "crm_webhook_receipt_retention_days", 30)
		automationDays := w.crmRetentionDays(ctx, "crm_automation_log_retention_days", 365)
		notificationDays := w.crmRetentionDays(ctx, "crm_internal_notification_retention_days", 90)
		statements = append(statements,
			retentionStatement{"crm email events", "audit",
				`DELETE FROM crm_email_events WHERE occurred_at < now() - make_interval(days => $1)`, []any{eventDays}},
			retentionStatement{"crm expired tracking links", "audit",
				`DELETE FROM crm_email_tracking_links
				 WHERE expires_at < now() - make_interval(days => $1)`, []any{linkGraceDays}},
			retentionStatement{"crm email clicks", "audit",
				`DELETE FROM crm_email_clicks WHERE clicked_at < now() - make_interval(days => $1)`, []any{eventDays}},
			retentionStatement{"crm expired attribution tokens", "audit",
				`DELETE FROM crm_attribution_tokens WHERE expires_at < now() - make_interval(days => $1)`, []any{linkGraceDays}},
			retentionStatement{"crm webhook receipts", "audit",
				`DELETE FROM crm_webhook_receipts WHERE received_at < now() - make_interval(days => $1)`, []any{webhookDays}},
			retentionStatement{"crm automation log", "audit",
				`DELETE FROM crm_automation_log WHERE created_at < now() - make_interval(days => $1)`, []any{automationDays}},
			retentionStatement{"crm internal notifications", "notifications",
				`DELETE FROM crm_internal_notifications
				 WHERE status IN ('sent','failed','dead_letter','skipped') AND created_at < now() - make_interval(days => $1)`, []any{notificationDays}},
		)
	}
	for _, statement := range statements {
		if held[statement.scope] {
			slog.Info("retention skipped: legal hold active", "dataset", statement.name)
			continue
		}
		tag, err := w.pool.Exec(ctx, statement.sql, statement.args...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			slog.Info("retention cleanup", "dataset", statement.name, "rows", tag.RowsAffected())
		}
	}
	return nil
}

// crmRetentionDays reads a positive CRM retention setting, falling back to a
// safe default for missing or invalid values.
func (w *RetentionWorker) crmRetentionDays(ctx context.Context, key string, fallback int) int {
	var raw string
	if err := w.pool.QueryRow(ctx, `SELECT COALESCE(value #>> '{}', '') FROM crm_settings WHERE key=$1`, key).Scan(&raw); err != nil {
		return fallback
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 || n > 3650 {
		return fallback
	}
	return n
}
