package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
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
	if err := w.ProcessOnce(ctx); err != nil && ctx.Err() == nil {
		slog.Error("retention worker", "error", err)
	}
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.ProcessOnce(ctx); err != nil && ctx.Err() == nil {
				slog.Error("retention worker", "error", err)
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
	statements := []struct {
		name  string
		scope string
		sql   string
	}{
		{
			"staff sessions", "sessions",
			`DELETE FROM sessions
			 WHERE expires_at < now() - INTERVAL '30 days'
			    OR (revoked_at IS NOT NULL AND revoked_at < now() - INTERVAL '30 days')`,
		},
		{
			"buyer sessions", "sessions",
			`DELETE FROM customer_sessions
			 WHERE expires_at < now() - INTERVAL '30 days'
			    OR (revoked_at IS NOT NULL AND revoked_at < now() - INTERVAL '30 days')`,
		},
		{
			"portal sessions", "sessions",
			`DELETE FROM portal_sessions
			 WHERE expires_at < now() - INTERVAL '30 days'
			    OR (revoked_at IS NOT NULL AND revoked_at < now() - INTERVAL '30 days')`,
		},
		{
			"password resets", "sessions",
			`DELETE FROM customer_password_resets
			 WHERE used_at IS NOT NULL OR expires_at < now() - INTERVAL '7 days'`,
		},
		{
			"read notifications", "notifications",
			`DELETE FROM notifications
			 WHERE read_at IS NOT NULL AND created_at < now() - INTERVAL '90 days'`,
		},
		{
			"old audit logs", "audit",
			`DELETE FROM audit_logs
			 WHERE created_at < now() - INTERVAL '730 days'`,
		},
	}
	for _, statement := range statements {
		if held[statement.scope] {
			slog.Info("retention skipped: legal hold active", "dataset", statement.name)
			continue
		}
		tag, err := w.pool.Exec(ctx, statement.sql)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			slog.Info("retention cleanup", "dataset", statement.name, "rows", tag.RowsAffected())
		}
	}
	return nil
}
