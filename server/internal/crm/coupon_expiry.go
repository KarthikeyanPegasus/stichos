package crm

import (
	"context"
	"log/slog"
	"time"

	"github.com/sewio/sewio/internal/observability"
)

// ProcessCouponExpiryOnce expires abandoned pending coupon applications so
// their reserved redemption quota is released. Completed/paid redemptions are
// never touched, and each row is locked and transitioned idempotently.
func (w *Worker) ProcessCouponExpiryOnce(ctx context.Context) error {
	ctx, corrID := observability.WorkerContext(ctx, "crm_coupon_expiry")
	ttlMinutes := w.settingsInt(ctx, "coupon_pending_redemption_ttl_minutes", 1440)
	if ttlMinutes <= 0 {
		ttlMinutes = 1440
	}
	cutoff := w.now().Add(-time.Duration(ttlMinutes) * time.Minute)
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	rows, err := tx.Query(ctx, `
		SELECT id::text, coupon_id::text
		FROM crm_coupon_redemptions
		WHERE redemption_status='applied' AND payment_status='pending'
		  AND applied_at < $1
		ORDER BY applied_at
		LIMIT 200
		FOR UPDATE SKIP LOCKED`, cutoff)
	if err != nil {
		return err
	}
	type pending struct{ id, couponID string }
	var due []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.id, &p.couponID); err != nil {
			rows.Close()
			return err
		}
		due = append(due, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	expired := 0
	for _, p := range due {
		tag, err := tx.Exec(ctx, `
			UPDATE crm_coupon_redemptions
			SET redemption_status='expired',
			    metadata = metadata || '{"expired_by":"system","quota_released":true}'::jsonb,
			    updated_at=now()
			WHERE id=$1 AND redemption_status='applied' AND payment_status='pending'`, p.id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `
			UPDATE crm_coupons
			SET redemption_count=GREATEST(redemption_count-1,0), updated_at=now()
			WHERE id=$1`, p.couponID); err != nil {
			return err
		}
		expired++
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if expired > 0 {
		observability.IncCounter("sewio_crm_coupon_redemptions_expired_total", nil, float64(expired))
		slog.InfoContext(ctx, "expired pending coupon redemptions", "worker", "crm_coupon_expiry",
			"correlation_id", corrID, "expired", expired, "ttl_minutes", ttlMinutes)
	}
	return nil
}
