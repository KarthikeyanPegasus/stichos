package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/observability"
)

// ExpiryWorker raises one shelf-life alert per tenant per day for lots that are
// expired or expiring within 30 days and still hold stock.
type ExpiryWorker struct {
	pool     *pgxpool.Pool
	interval time.Duration
}

func NewExpiryWorker(pool *pgxpool.Pool) *ExpiryWorker {
	return &ExpiryWorker{pool: pool, interval: 6 * time.Hour}
}

func (w *ExpiryWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "expiry")
			werr := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("expiry", werr)
			if werr != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "expiry worker", "correlation_id", corrID, "error", werr)
			}
		}
	}
}

func (w *ExpiryWorker) ProcessOnce(ctx context.Context) error {
	rows, err := w.pool.Query(ctx, `
		SELECT l.tenant_id::text, count(*)
		FROM material_lots l
		JOIN inventory_balances b ON b.tenant_id=l.tenant_id AND b.material_id=l.material_id AND b.lot_id=l.id
		WHERE l.expiry_date IS NOT NULL AND l.expiry_date <= CURRENT_DATE + 30
		  AND l.quality_status <> 'rejected'
		  AND (b.on_hand_quantity - b.reserved_quantity) > 0
		GROUP BY l.tenant_id`)
	if err != nil {
		return err
	}
	type tenantAlert struct {
		tenantID string
		count    int
	}
	alerts := []tenantAlert{}
	for rows.Next() {
		var alert tenantAlert
		if err := rows.Scan(&alert.tenantID, &alert.count); err != nil {
			rows.Close()
			return err
		}
		alerts = append(alerts, alert)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, alert := range alerts {
		title := fmt.Sprintf("%d lot(s) expiring soon", alert.count)
		body := "Review lots expiring within 30 days and issue them first-in, first-out."
		if _, err := w.pool.Exec(ctx, `
			INSERT INTO notifications (tenant_id, recipient_user_id, event_key, entity_type, title, body, priority)
			SELECT $1, tm.user_id, 'inventory.expiry_alert', 'tenant', $2, $3, 'high'
			FROM tenant_memberships tm
			WHERE tm.tenant_id=$1 AND tm.status='active'
			  AND NOT EXISTS (
			    SELECT 1 FROM notifications n
			    WHERE n.tenant_id=$1 AND n.recipient_user_id=tm.user_id
			      AND n.event_key='inventory.expiry_alert' AND n.created_at >= CURRENT_DATE
			  )`, alert.tenantID, title, body); err != nil {
			return err
		}
	}
	return nil
}
