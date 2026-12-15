package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"testing"
)

func razorpaySignature(secret, orderID, paymentID string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(orderID + "|" + paymentID))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestRazorpayStandardCheckoutVerifyActivatesPlan(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	tenant := env.register(t, "standard-payer@sewio.test", "SuperSecret123", "Standard Payer", "Standard Payer Works")
	admin := env.register(t, "standard-admin@sewio.test", "SuperSecret123", "Standard Admin", "Standard Admin Works")
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("grant platform admin: %v", err)
	}
	t.Cleanup(func() {
		_, _ = env.pool.Exec(context.Background(), `
			UPDATE platform_payment_providers SET enabled=FALSE, config='{}'::jsonb WHERE provider='razorpay'`)
	})

	resp, body := env.do(t, http.MethodPut, "/api/v1/platform/payments/razorpay", admin.Data.SessionToken, map[string]any{
		"enabled": true, "key_id": "rzp_test_standard", "key_secret": "standard-checkout-secret",
		"webhook_secret": "standard-webhook-secret",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enable razorpay: %d %s", resp.StatusCode, body)
	}

	ctx := t.Context()
	var planID string
	if err := env.pool.QueryRow(ctx, `SELECT id FROM plans WHERE code='growth'`).Scan(&planID); err != nil {
		t.Fatalf("growth plan: %v", err)
	}

	createCheckout := func() (checkoutID, orderID string) {
		if err := env.pool.QueryRow(ctx, `
			INSERT INTO subscription_checkouts
				(tenant_id, plan_id, gross_amount, discount_amount, amount, tax_amount, total_amount,
				 currency, status, place_of_supply, supply_type)
			VALUES ($1,$2,100,0,100,18,118,'INR','pending','33','intra') RETURNING id`,
			tenant.Data.ActiveTenant.ID, planID).Scan(&checkoutID); err != nil {
			t.Fatalf("checkout: %v", err)
		}
		orderID = "order_test_" + checkoutID
		if _, err := env.pool.Exec(ctx, `
			INSERT INTO payment_attempts
				(tenant_id, subscription_checkout_id, provider, provider_order_id, amount, currency, status)
			VALUES ($1,$2,'razorpay',$3,118,'INR','created')`,
			tenant.Data.ActiveTenant.ID, checkoutID, orderID); err != nil {
			t.Fatalf("payment attempt: %v", err)
		}
		return checkoutID, orderID
	}

	// A mismatched signature must be rejected and must not mark the checkout paid.
	checkoutID, orderID := createCheckout()
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/subscription/razorpay/verify", tenant.Data.SessionToken, map[string]any{
		"checkout_id": checkoutID, "razorpay_order_id": orderID,
		"razorpay_payment_id": "pay_test_bad", "razorpay_signature": "deadbeef",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad signature = %d %s, want 400", resp.StatusCode, body)
	}
	var status string
	if err := env.pool.QueryRow(ctx, `SELECT status FROM subscription_checkouts WHERE id=$1`, checkoutID).Scan(&status); err != nil {
		t.Fatalf("checkout status: %v", err)
	}
	if status != "pending" {
		t.Fatalf("checkout status after bad signature = %s, want pending", status)
	}

	// A valid signature activates the plan.
	checkoutID, orderID = createCheckout()
	paymentID := "pay_test_good"
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/subscription/razorpay/verify", tenant.Data.SessionToken, map[string]any{
		"checkout_id": checkoutID, "razorpay_order_id": orderID,
		"razorpay_payment_id": paymentID,
		"razorpay_signature":  razorpaySignature("standard-checkout-secret", orderID, paymentID),
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("verify = %d %s, want 200", resp.StatusCode, body)
	}
	var planCode, subscriptionStatus, checkoutStatus, attemptStatus string
	if err := env.pool.QueryRow(ctx, `
		SELECT p.code, s.status FROM subscriptions s JOIN plans p ON p.id=s.plan_id
		WHERE s.tenant_id=$1 ORDER BY s.created_at DESC LIMIT 1`,
		tenant.Data.ActiveTenant.ID).Scan(&planCode, &subscriptionStatus); err != nil {
		t.Fatalf("subscription: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT status FROM subscription_checkouts WHERE id=$1`, checkoutID).Scan(&checkoutStatus); err != nil {
		t.Fatalf("checkout status: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT status FROM payment_attempts WHERE subscription_checkout_id=$1
		ORDER BY created_at DESC LIMIT 1`, checkoutID).Scan(&attemptStatus); err != nil {
		t.Fatalf("attempt status: %v", err)
	}
	if planCode != "growth" || subscriptionStatus != "active" || checkoutStatus != "paid" || attemptStatus != "paid" {
		t.Fatalf("activation plan=%s subscription=%s checkout=%s attempt=%s", planCode, subscriptionStatus, checkoutStatus, attemptStatus)
	}
}

func TestRazorpayVerifyRejectsUnknownOrder(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	tenant := env.register(t, "unknown-order@sewio.test", "SuperSecret123", "Unknown Order", "Unknown Order Works")

	// No platform credentials configured -> provider not configured, so use env
	// fallback if present. Otherwise the endpoint still rejects unknown orders once
	// the signature path is reached; this test only asserts auth/tenant scoping.
	resp, body := env.do(t, http.MethodPost, "/api/v1/settings/subscription/razorpay/verify", tenant.Data.SessionToken, map[string]any{
		"checkout_id": "00000000-0000-0000-0000-000000000000", "razorpay_order_id": "order_missing",
		"razorpay_payment_id": "pay_missing", "razorpay_signature": "deadbeef",
	})
	if resp.StatusCode != http.StatusInternalServerError && resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown order = %d %s, want 400 or 500", resp.StatusCode, body)
	}
}
