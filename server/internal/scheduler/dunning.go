package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/observability"

	"github.com/sewio/sewio/internal/dunning"
)

// DunningWorker queues customer payment reminders on a schedule.
type DunningWorker struct {
	pool     *pgxpool.Pool
	interval time.Duration
}

func NewDunningWorker(pool *pgxpool.Pool) *DunningWorker {
	return &DunningWorker{pool: pool, interval: time.Hour}
}

func (w *DunningWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "dunning")
			werr := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("dunning", werr)
			if werr != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "dunning worker", "correlation_id", corrID, "error", werr)
			}
		}
	}
}

// ProcessOnce runs reminders for every tenant with open, due invoices.
func (w *DunningWorker) ProcessOnce(ctx context.Context) error {
	rows, err := w.pool.Query(ctx, `
		SELECT DISTINCT tenant_id::text FROM sales_invoices
		WHERE status IN ('issued','partially_paid')
		  AND (grand_total + debit_total - credit_total - amount_paid) > 0
		  AND due_date <= CURRENT_DATE + 30`)
	if err != nil {
		return err
	}
	tenants := []string{}
	for rows.Next() {
		var tenantID string
		if err := rows.Scan(&tenantID); err != nil {
			rows.Close()
			return err
		}
		tenants = append(tenants, tenantID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, tenantID := range tenants {
		if _, err := dunning.ProcessTenant(ctx, w.pool, tenantID, false); err != nil {
			slog.Error("dunning tenant", "tenant", tenantID, "error", err)
		}
	}
	return nil
}
