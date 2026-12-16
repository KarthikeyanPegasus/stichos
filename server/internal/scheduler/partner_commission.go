package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/observability"
	"github.com/sewio/sewio/internal/partners"
)

type PartnerCommissionWorker struct {
	pool     *pgxpool.Pool
	interval time.Duration
}

func NewPartnerCommissionWorker(pool *pgxpool.Pool) *PartnerCommissionWorker {
	return &PartnerCommissionWorker{pool: pool, interval: 6 * time.Hour}
}

func (w *PartnerCommissionWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "partner_commission")
			_, werr := partners.AccrueCommissions(cycleCtx, w.pool)
			observability.RecordWorkerRun("partner_commission", werr)
			if werr != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "partner commission worker", "correlation_id", corrID, "error", werr)
			}
		}
	}
}
