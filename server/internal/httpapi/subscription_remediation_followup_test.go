package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/integrations"
)

// TestRemediationProviderOrderCreatedAfterCheckoutStateChanged ensures a
// provider order returned after a concurrent checkout state transition is
// committed as reconciliation even though the client receives an error and the
// checkout is no longer pending.
func TestRemediationProviderOrderCreatedAfterCheckoutStateChanged(t *testing.T) {
	t.Run("HostedCheckout", func(t *testing.T) {
		env, _, _, token, tenantID, _ := remediationSetupCase(t, "ORPH1", 1, 1)
		original := createHostedSubscriptionCheckout
		createHostedSubscriptionCheckout = func(ctx context.Context, provider string, config map[string]any, req integrations.CheckoutRequest) (integrations.CheckoutResult, error) {
			if _, err := env.pool.Exec(context.Background(), `
				UPDATE subscription_checkouts SET status='superseded', status_reason='test_concurrent_supersede', updated_at=now()
				WHERE id=$1 AND status='pending'`, req.InvoiceID); err != nil {
				return integrations.CheckoutResult{}, err
			}
			return integrations.CheckoutResult{
				ProviderOrderID: "plink_orphan_hosted",
				CheckoutURL:     "https://pay.example.invalid/orphan-hosted",
				Status:          "created",
				Raw:             map[string]any{"id": "plink_orphan_hosted"},
			}, nil
		}
		t.Cleanup(func() { createHostedSubscriptionCheckout = original })

		resp, body := env.do(t, http.MethodPost, "/api/v1/settings/subscription/checkout", token, map[string]any{
			"plan_id": remediationPlanID(t, env, "starter"), "coupon_code": "ORPH1",
		})
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("hosted orphan order status = %d, want 422: %s", resp.StatusCode, body)
		}
		var checkoutID, checkoutStatus string
		if err := env.pool.QueryRow(t.Context(), `
			SELECT id::text, status FROM subscription_checkouts WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 1`,
			tenantID).Scan(&checkoutID, &checkoutStatus); err != nil {
			t.Fatalf("checkout row: %v", err)
		}
		if checkoutStatus != checkoutStatusSuperseded {
			t.Fatalf("checkout status = %s, want superseded", checkoutStatus)
		}
		var reason, reconStatus string
		var reconCheckout string
		if err := env.pool.QueryRow(t.Context(), `
			SELECT reason, status, COALESCE(subscription_checkout_id::text,'')
			FROM payment_reconciliations WHERE tenant_id=$1 AND provider_order_id='plink_orphan_hosted'`,
			tenantID).Scan(&reason, &reconStatus, &reconCheckout); err != nil {
			t.Fatalf("orphan hosted provider order was not reconciled (committed): %v", err)
		}
		if reason != "provider_order_created_checkout_not_pending" || reconStatus != "open" || reconCheckout != checkoutID {
			t.Fatalf("hosted orphan reconciliation wrong: reason=%s status=%s checkout=%s (want %s)",
				reason, reconStatus, reconCheckout, checkoutID)
		}
		var attempts int
		_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM payment_attempts WHERE subscription_checkout_id=$1`, checkoutID).Scan(&attempts)
		if attempts != 0 {
			t.Fatalf("orphan order unexpectedly inserted %d payment attempts", attempts)
		}
	})

	t.Run("RazorpayOrder", func(t *testing.T) {
		env, _, _, token, tenantID, _ := remediationSetupCase(t, "ORPH2", 1, 1)
		original := createRazorpaySubscriptionOrder
		createRazorpaySubscriptionOrder = func(ctx context.Context, config map[string]any, amount decimal.Decimal, currency, receipt string, notes map[string]string) (integrations.RazorpayOrder, error) {
			if _, err := env.pool.Exec(context.Background(), `
				UPDATE subscription_checkouts SET status='superseded', status_reason='test_concurrent_supersede', updated_at=now()
				WHERE id=$1 AND status='pending'`, receipt); err != nil {
				return integrations.RazorpayOrder{}, err
			}
			return integrations.RazorpayOrder{
				ID: "order_orphan_razorpay", Amount: amount.Mul(decimal.NewFromInt(100)).IntPart(),
				Currency: "INR", Status: "created", Raw: map[string]any{"id": "order_orphan_razorpay"},
			}, nil
		}
		t.Cleanup(func() { createRazorpaySubscriptionOrder = original })

		resp, body := env.do(t, http.MethodPost, "/api/v1/settings/subscription/razorpay/order", token, map[string]any{
			"plan_id": remediationPlanID(t, env, "starter"), "coupon_code": "ORPH2",
		})
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("razorpay orphan order status = %d, want 422: %s", resp.StatusCode, body)
		}
		var checkoutID, checkoutStatus string
		if err := env.pool.QueryRow(t.Context(), `
			SELECT id::text, status FROM subscription_checkouts WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 1`,
			tenantID).Scan(&checkoutID, &checkoutStatus); err != nil {
			t.Fatalf("checkout row: %v", err)
		}
		if checkoutStatus != checkoutStatusSuperseded {
			t.Fatalf("checkout status = %s, want superseded", checkoutStatus)
		}
		var reason, reconStatus string
		var reconCheckout string
		if err := env.pool.QueryRow(t.Context(), `
			SELECT reason, status, COALESCE(subscription_checkout_id::text,'')
			FROM payment_reconciliations WHERE tenant_id=$1 AND provider_order_id='order_orphan_razorpay'`,
			tenantID).Scan(&reason, &reconStatus, &reconCheckout); err != nil {
			t.Fatalf("orphan razorpay provider order was not reconciled (committed): %v", err)
		}
		if reason != "provider_order_created_checkout_not_pending" || reconStatus != "open" || reconCheckout != checkoutID {
			t.Fatalf("razorpay orphan reconciliation wrong: reason=%s status=%s checkout=%s (want %s)",
				reason, reconStatus, reconCheckout, checkoutID)
		}
		var attempts int
		_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM payment_attempts WHERE subscription_checkout_id=$1`, checkoutID).Scan(&attempts)
		if attempts != 0 {
			t.Fatalf("orphan order unexpectedly inserted %d payment attempts", attempts)
		}
	})
}

// TestRemediationReusedCouponRedemptionRefreshesAppliedAt ensures binding a
// stale signup coupon reservation to a new checkout refreshes applied_at so the
// expiry worker does not immediately expire the fresh checkout.
func TestRemediationReusedCouponRedemptionRefreshesAppliedAt(t *testing.T) {
	env, _, _, _, tenantID, userID := remediationSetupCase(t, "REUSE", 5, 5)
	var redemptionID string
	err := env.pool.QueryRow(t.Context(), `
		SELECT id::text FROM crm_coupon_redemptions
		WHERE coupon_code='REUSE' AND tenant_id=$1 AND redemption_status='applied'
		  AND subscription_checkout_id IS NULL ORDER BY created_at DESC LIMIT 1`, tenantID).Scan(&redemptionID)
	if err != nil {
		// No signup application was created by registration in this setup; seed
		// the equivalent unbound applied signup redemption directly.
		var couponID, campaignID, code string
		if qerr := env.pool.QueryRow(t.Context(), `
			SELECT id::text, coupon_campaign_id::text, code FROM crm_coupons WHERE code='REUSE'`).Scan(&couponID, &campaignID, &code); qerr != nil {
			t.Fatalf("coupon row: %v", qerr)
		}
		if err := env.pool.QueryRow(t.Context(), `
			INSERT INTO crm_coupon_redemptions
				(coupon_id, coupon_campaign_id, coupon_code, tenant_id, user_id, customer_email,
				 plan_code, billing_frequency, original_price, discount_applied, final_price,
				 payment_status, redemption_status, applied_at)
			SELECT $1,$2,$3,$4,$5,u.email,'starter','monthly',1499,149.90,1349.10,
			       'pending','applied',now()-interval '48 hours'
			FROM users u WHERE u.id=$5 RETURNING id::text`, couponID, campaignID, code, tenantID, userID).Scan(&redemptionID); err != nil {
			t.Fatalf("seed unbound signup redemption: %v", err)
		}
		if _, err := env.pool.Exec(t.Context(), `UPDATE crm_coupons SET redemption_count=1 WHERE code='REUSE'`); err != nil {
			t.Fatalf("seed coupon redemption_count: %v", err)
		}
	} else {
		if _, err := env.pool.Exec(t.Context(), `
			UPDATE crm_coupon_redemptions SET applied_at=now()-interval '48 hours' WHERE id=$1`, redemptionID); err != nil {
			t.Fatalf("backdate signup redemption: %v", err)
		}
	}

	checkout := remediationCreateCheckout(t, env, tenantID, userID, remediationPlanID(t, env, "starter"), "REUSE")
	var appliedAt time.Time
	if err := env.pool.QueryRow(t.Context(), `
		SELECT applied_at FROM crm_coupon_redemptions WHERE subscription_checkout_id=$1`, checkout.ID).Scan(&appliedAt); err != nil {
		t.Fatalf("bound redemption row: %v", err)
	}
	if time.Since(appliedAt) > 5*time.Minute || appliedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("reused redemption applied_at was not refreshed: %v (now %v)", appliedAt, time.Now())
	}

	worker := crm.NewWorker(env.pool)
	if err := worker.ProcessCouponExpiryOnce(t.Context()); err != nil {
		t.Fatalf("expiry worker: %v", err)
	}
	var checkoutStatus, redemptionStatus, paymentStatus string
	_ = env.pool.QueryRow(t.Context(), `SELECT status FROM subscription_checkouts WHERE id=$1`, checkout.ID).Scan(&checkoutStatus)
	_ = env.pool.QueryRow(t.Context(), `
		SELECT redemption_status, payment_status FROM crm_coupon_redemptions WHERE subscription_checkout_id=$1`,
		checkout.ID).Scan(&redemptionStatus, &paymentStatus)
	if checkoutStatus != checkoutStatusPending || redemptionStatus != "applied" || paymentStatus != "pending" {
		t.Fatalf("fresh checkout/reused redemption expired immediately: checkout=%s redemption=%s/%s",
			checkoutStatus, redemptionStatus, paymentStatus)
	}
}
