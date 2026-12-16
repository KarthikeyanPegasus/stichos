package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/observability"
)

// TenantHealthWorker detects trial or paying tenants that have gone quiet and
// raises a platform alert so customer success can follow up.
type TenantHealthWorker struct {
	pool     *pgxpool.Pool
	interval time.Duration
}

func NewTenantHealthWorker(pool *pgxpool.Pool) *TenantHealthWorker {
	return &TenantHealthWorker{pool: pool, interval: 6 * time.Hour}
}

func (w *TenantHealthWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "tenant_health")
			werr := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("tenant_health", werr)
			if werr != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "tenant health worker", "correlation_id", corrID, "error", werr)
			}
		}
	}
}

func (w *TenantHealthWorker) ProcessOnce(ctx context.Context) error {
	rows, err := w.pool.Query(ctx, `
		WITH activity AS (
			SELECT t.id, t.display_name, t.status,
			       GREATEST(t.updated_at,
			         COALESCE((SELECT max(s.last_seen_at) FROM sessions s WHERE s.active_tenant_id=t.id), t.updated_at),
			         COALESCE((SELECT max(a.created_at) FROM audit_logs a WHERE a.tenant_id=t.id), t.updated_at),
			         COALESCE((SELECT max(o.created_at) FROM sales_orders o WHERE o.tenant_id=t.id), t.updated_at),
			         COALESCE((SELECT max(op.updated_at) FROM onboarding_progress op WHERE op.tenant_id=t.id), t.updated_at)
			       ) AS last_activity
			FROM tenants t WHERE t.status IN ('trial','active','past_due')
		)
		SELECT id, display_name, status, last_activity,
		       CASE WHEN status='trial' THEN 7 WHEN status='past_due' THEN 14 ELSE 30 END AS threshold_days
		FROM activity
		WHERE last_activity < now() - (CASE WHEN status='trial' THEN 7
		       WHEN status='past_due' THEN 14 ELSE 30 END) * interval '1 day'
		  AND NOT EXISTS (
		    SELECT 1 FROM alert_events e
		    WHERE e.tenant_id=activity.id AND e.rule_key='tenant_inactivity' AND e.status='open')`)
	if err != nil {
		return err
	}
	type candidate struct {
		id, name, status string
		lastActivity     time.Time
		thresholdDays    int
	}
	var candidates []candidate
	for rows.Next() {
		var item candidate
		if err := rows.Scan(&item.id, &item.name, &item.status, &item.lastActivity, &item.thresholdDays); err != nil {
			rows.Close()
			return err
		}
		candidates = append(candidates, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range candidates {
		days := int(time.Since(item.lastActivity).Hours() / 24)
		if _, err := w.pool.Exec(ctx, `
			INSERT INTO alert_events (rule_key, severity, title, body, payload, tenant_id)
			VALUES ('tenant_inactivity','medium',$1,$2,$3,$4)`,
			"Tenant inactivity: "+item.name,
			item.name+" has had no recorded activity for "+itoa(days)+" days.",
			map[string]any{"tenant_id": item.id, "status": item.status,
				"days_inactive": days, "last_activity_at": item.lastActivity,
				"threshold_days": item.thresholdDays},
			item.id); err != nil {
			return err
		}
	}
	return nil
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	pos := len(digits)
	for value > 0 {
		pos--
		digits[pos] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[pos:])
}
