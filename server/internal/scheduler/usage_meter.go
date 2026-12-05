package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/metering"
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
			if err := metering.RefreshAll(ctx, w.pool); err != nil && ctx.Err() == nil {
				slog.Error("usage meter worker", "error", err)
			}
		}
	}
}
