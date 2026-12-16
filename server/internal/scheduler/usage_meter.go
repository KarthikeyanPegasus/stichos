package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/metering"
	"github.com/sewio/sewio/internal/observability"
)

type UsageMeterWorker struct {
	pool     *pgxpool.Pool
	interval time.Duration
}

func NewUsageMeterWorker(pool *pgxpool.Pool) *UsageMeterWorker {
	return &UsageMeterWorker{pool: pool, interval: 6 * time.Hour}
}

func (w *UsageMeterWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "usage_meter")
			werr := metering.RefreshAll(cycleCtx, w.pool)
			observability.RecordWorkerRun("usage_meter", werr)
			if werr != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "usage meter worker", "correlation_id", corrID, "error", werr)
			}
		}
	}
}
