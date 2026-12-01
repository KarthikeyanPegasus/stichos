package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// LifecycleWorker applies time-based subscription transitions: expired trials
// and suspension after the seven-day grace period.
type LifecycleWorker struct {
	pool     *pgxpool.Pool
	interval time.Duration
}

func NewLifecycleWorker(pool *pgxpool.Pool) *LifecycleWorker {
	return &LifecycleWorker{pool: pool, interval: 5 * time.Minute}
}

func (w *LifecycleWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.ProcessOnce(ctx); err != nil && ctx.Err() == nil {
				slog.Error("subscription lifecycle worker", "error", err)
			}
		}
	}
}

func (w *LifecycleWorker) ProcessOnce(ctx context.Context) error {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	rows, err := tx.Query(ctx, `
		UPDATE subscriptions SET status='expired', updated_at=now()
		WHERE status='trial' AND trial_end IS NOT NULL AND trial_end < now()
		RETURNING id, tenant_id`)
	if err != nil {
		return err
	}
	type changed struct{ subID, tenantID string }
	var expiredTrials []changed
	for rows.Next() {
		var c changed
		if err := rows.Scan(&c.subID, &c.tenantID); err != nil {
			rows.Close()
			return err
		}
		expiredTrials = append(expiredTrials, c)
	}
	rows.Close()
	for _, c := range expiredTrials {
		if err := recordLifecycle(ctx, tx, c.tenantID, c.subID, "trial_expired"); err != nil {
			return err
		}
	}

	rows, err = tx.Query(ctx, `
		UPDATE subscriptions SET status='suspended', updated_at=now()
		WHERE status IN ('active','past_due') AND period_end IS NOT NULL
		  AND period_end < now() - interval '7 days'
		RETURNING id, tenant_id`)
	if err != nil {
		return err
	}
	var suspendedSubs []changed
	for rows.Next() {
		var s changed
		if err := rows.Scan(&s.subID, &s.tenantID); err != nil {
			rows.Close()
			return err
		}
		suspendedSubs = append(suspendedSubs, s)
	}
	rows.Close()
	for _, s := range suspendedSubs {
		if err := recordLifecycle(ctx, tx, s.tenantID, s.subID, "subscription_suspended"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tenants SET status='suspended' WHERE id=$1`, s.tenantID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func recordLifecycle(ctx context.Context, tx pgx.Tx, tenantID, subscriptionID, event string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO subscription_events (tenant_id, subscription_id, event_type, payload)
		VALUES ($1,$2,$3,'{}'::jsonb)`, tenantID, subscriptionID, event); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
		VALUES ($1,$2,'subscription',$3,$4)`, tenantID, event, subscriptionID,
		map[string]any{"event": event}); err != nil {
		return err
	}
	return nil
}
