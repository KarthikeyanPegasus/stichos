package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/observability"
)

// ProductionRiskWorker raises a daily early-warning notification for overdue
// work orders and delayed stages.
type ProductionRiskWorker struct {
	pool     *pgxpool.Pool
	interval time.Duration
}

func NewProductionRiskWorker(pool *pgxpool.Pool) *ProductionRiskWorker {
	return &ProductionRiskWorker{pool: pool, interval: 6 * time.Hour}
}

func (w *ProductionRiskWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "production_risk")
			werr := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("production_risk", werr)
			if werr != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "production risk worker", "correlation_id", corrID, "error", werr)
			}
		}
	}
}

func (w *ProductionRiskWorker) ProcessOnce(ctx context.Context) error {
	rows, err := w.pool.Query(ctx, `
		SELECT wo.tenant_id::text, count(DISTINCT wo.id),
		       (SELECT count(*) FROM work_order_stages ws
		        WHERE ws.tenant_id=wo.tenant_id AND ws.status NOT IN ('completed','skipped','cancelled')
		          AND ws.planned_end < CURRENT_DATE) AS delayed
		FROM work_orders wo
		WHERE wo.status NOT IN ('completed','closed','cancelled')
		  AND wo.planned_end < CURRENT_DATE
		GROUP BY wo.tenant_id`)
	if err != nil {
		return err
	}
	type alert struct {
		tenantID string
		overdue  int
		delayed  int
	}
	alerts := []alert{}
	for rows.Next() {
		var item alert
		if err := rows.Scan(&item.tenantID, &item.overdue, &item.delayed); err != nil {
			rows.Close()
			return err
		}
		alerts = append(alerts, item)
	}
	rows.Close()
	for _, item := range alerts {
		title := fmt.Sprintf("%d overdue work order(s)", item.overdue)
		body := fmt.Sprintf("%d work orders are past their planned end date; %d stages are delayed.", item.overdue, item.delayed)
		if _, err := w.pool.Exec(ctx, `
			INSERT INTO notifications (tenant_id, recipient_user_id, event_key, entity_type, title, body, priority)
			SELECT $1, tm.user_id, 'production.at_risk', 'tenant', $2, $3, 'high'
			FROM tenant_memberships tm
			WHERE tm.tenant_id=$1 AND tm.status='active'
			  AND NOT EXISTS (
			    SELECT 1 FROM notifications n
			    WHERE n.tenant_id=$1 AND n.recipient_user_id=tm.user_id
			      AND n.event_key='production.at_risk' AND n.created_at >= CURRENT_DATE
			  )`, item.tenantID, title, body); err != nil {
			return err
		}
	}
	return nil
}
