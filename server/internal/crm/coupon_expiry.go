package crm

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/observability"
)

// ProcessCouponExpiryOnce expires abandoned pending coupon applications so
// their reserved redemption quota is released. It also closes the associated
// pending checkout and marks pending provider attempts expired; checkout rows
// whose payment already succeeded are never expired. Completed/paid
// redemptions are never touched. Each row is locked and transitioned
// idempotently under the tenant subscription lifecycle advisory lock.
func (w *Worker) ProcessCouponExpiryOnce(ctx context.Context) error {
	ctx, corrID := observability.WorkerContext(ctx, "crm_coupon_expiry")
	ttlMinutes := w.settingsInt(ctx, "coupon_pending_redemption_ttl_minutes", 1440)
	if ttlMinutes <= 0 {
		ttlMinutes = 1440
	}
	cutoff := w.now().Add(-time.Duration(ttlMinutes) * time.Minute)

	candidateRows, err := w.pool.Query(ctx, `
		SELECT id::text
		FROM crm_coupon_redemptions
		WHERE redemption_status='applied' AND payment_status='pending'
		  AND applied_at < $1
		ORDER BY applied_at
		LIMIT 200`, cutoff)
	if err != nil {
		return err
	}
	var candidateIDs []string
	for candidateRows.Next() {
		var id string
		if err := candidateRows.Scan(&id); err != nil {
			candidateRows.Close()
			return err
		}
		candidateIDs = append(candidateIDs, id)
	}
	candidateRows.Close()
	if err := candidateRows.Err(); err != nil {
		return err
	}

	expired := 0
	for _, id := range candidateIDs {
		didExpire, err := w.expirePendingRedemption(ctx, id, cutoff)
		if err != nil {
			return err
		}
		if didExpire {
			expired++
		}
	}
	if expired > 0 {
		observability.IncCounter("sewio_crm_coupon_redemptions_expired_total", nil, float64(expired))
		slog.InfoContext(ctx, "expired pending coupon redemptions", "worker", "crm_coupon_expiry",
			"correlation_id", corrID, "expired", expired, "ttl_minutes", ttlMinutes)
	}
	return nil
}

func (w *Worker) expirePendingRedemption(ctx context.Context, redemptionID string, cutoff time.Time) (bool, error) {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	var tenantID, couponID, checkoutID string
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(tenant_id::text,''), coupon_id::text, COALESCE(subscription_checkout_id::text,'')
		FROM crm_coupon_redemptions
		WHERE id=$1`, redemptionID).Scan(&tenantID, &couponID, &checkoutID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if tenantID != "" {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('subscription-lifecycle'), hashtext($1))`, tenantID); err != nil {
			return false, err
		}
	}
	checkoutStatus := ""
	if checkoutID != "" {
		err := tx.QueryRow(ctx, `SELECT status FROM subscription_checkouts WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, checkoutID, tenantID).Scan(&checkoutStatus)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
		if errors.Is(err, pgx.ErrNoRows) {
			checkoutID = ""
		}
	}
	var currentStatus, paymentStatus string
	var appliedAt time.Time
	err = tx.QueryRow(ctx, `
		SELECT redemption_status, payment_status, applied_at
		FROM crm_coupon_redemptions
		WHERE id=$1 FOR UPDATE`, redemptionID).Scan(&currentStatus, &paymentStatus, &appliedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if currentStatus != "applied" || paymentStatus != "pending" || !appliedAt.Before(cutoff) {
		return false, nil
	}
	if checkoutStatus == "paid" {
		// A paid checkout must never have its redemption quota released.
		return false, nil
	}
	if checkoutID != "" && checkoutStatus == "pending" {
		if _, err := tx.Exec(ctx, `
			UPDATE subscription_checkouts
			SET status='expired', status_reason='coupon_reservation_expired', updated_at=now()
			WHERE id=$1 AND status='pending'`, checkoutID); err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE payment_attempts
			SET status='expired', raw=raw || $2::jsonb, updated_at=now()
			WHERE subscription_checkout_id=$1 AND status IN ('created','pending')`,
			checkoutID, `{"expired_reason":"coupon_reservation_expired"}`); err != nil {
			return false, err
		}
		tenant := tenantID
		entityID := checkoutID
		if err := audit.Record(ctx, tx, audit.Entry{
			TenantID: &tenant, Action: "payment.checkout_expired",
			EntityType: "subscription_checkout", EntityID: &entityID,
			After:  map[string]any{"status": "expired", "reason": "coupon_reservation_expired"},
			Reason: "coupon_reservation_expired", CorrelationID: observability.CorrelationID(ctx),
		}); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE crm_coupon_redemptions
		SET redemption_status='expired', payment_status='not_applicable',
		    metadata = metadata || '{"expired_by":"system","quota_released":true,"expired_reason":"ttl_expired"}'::jsonb,
		    updated_at=now()
		WHERE id=$1 AND redemption_status='applied' AND payment_status='pending'`, redemptionID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE crm_coupons
		SET redemption_count=GREATEST(redemption_count-1,0), updated_at=now()
		WHERE id=$1`, couponID); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}
