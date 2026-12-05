package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/shopspring/decimal"
)

func TestSubscriptionCheckoutCouponAndActivation(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "checkout@sewio.test", "SuperSecret123", "Checkout Owner", "Checkout Works")
	token := registered.Data.SessionToken
	tenantID := registered.Data.ActiveTenant.ID

	var planID, starterID string
	var price string
	if err := env.pool.QueryRow(t.Context(), `SELECT id, price::text FROM plans WHERE code='growth'`).Scan(&planID, &price); err != nil {
		t.Fatalf("growth plan: %v", err)
	}
	if err := env.pool.QueryRow(t.Context(), `SELECT id FROM plans WHERE code='starter'`).Scan(&starterID); err != nil {
		t.Fatalf("starter plan: %v", err)
	}

	if _, err := env.pool.Exec(t.Context(), `DELETE FROM plan_coupons WHERE code IN ('FREE100','TEN')`); err != nil {
		t.Fatalf("clear coupons: %v", err)
	}
	if _, err := env.pool.Exec(t.Context(), `
		INSERT INTO plan_coupons (plan_id, code, discount_type, discount_value, status)
		VALUES ($1, 'FREE100', 'percent', 100, 'active')`, planID); err != nil {
		t.Fatalf("coupon: %v", err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/settings/subscription/checkout", token, map[string]any{
		"plan_id": planID, "coupon_code": "FREE100",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("free checkout: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data struct {
			Activated bool   `json:"activated"`
			Amount    string `json:"amount"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode checkout: %v", err)
	}
	if !out.Data.Activated || !decimal.RequireFromString(out.Data.Amount).IsZero() {
		t.Fatalf("unexpected free checkout: %+v", out.Data)
	}
	var subscriptionPlan, subscriptionStatus string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT plan_id, status FROM subscriptions WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 1`,
		tenantID).Scan(&subscriptionPlan, &subscriptionStatus); err != nil {
		t.Fatalf("subscription: %v", err)
	}
	if subscriptionPlan != planID || subscriptionStatus != "active" {
		t.Fatalf("subscription not activated: plan=%s status=%s", subscriptionPlan, subscriptionStatus)
	}
	var redeemed int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT redeemed_count FROM plan_coupons WHERE code='FREE100'`).Scan(&redeemed); err != nil {
		t.Fatalf("coupon redemption: %v", err)
	}
	if redeemed != 1 {
		t.Fatalf("coupon redeemed=%d, want 1", redeemed)
	}
	var invoiceCount int
	var invoiceStatus string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*), COALESCE(max(status),'') FROM subscription_invoices WHERE tenant_id=$1`,
		tenantID).Scan(&invoiceCount, &invoiceStatus); err != nil {
		t.Fatalf("subscription invoice: %v", err)
	}
	if invoiceCount != 1 || invoiceStatus != "paid" {
		t.Fatalf("subscription invoices=%d status=%s", invoiceCount, invoiceStatus)
	}

	// A paid checkout without a payment provider creates a pending priced record.
	if _, err := env.pool.Exec(t.Context(), `
		INSERT INTO plan_coupons (plan_id, code, discount_type, discount_value, status)
		VALUES ($1, 'TEN', 'percent', 10, 'active')`, starterID); err != nil {
		t.Fatalf("coupon 2: %v", err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/subscription/checkout", token, map[string]any{
		"plan_id": starterID, "coupon_code": "TEN",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("paid checkout without provider = %d, want 422: %s", resp.StatusCode, body)
	}
	var gross, discount, amount string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT gross_amount::text, discount_amount::text, amount::text
		FROM subscription_checkouts WHERE tenant_id=$1 AND plan_id=$2 ORDER BY created_at DESC LIMIT 1`,
		tenantID, starterID).Scan(&gross, &discount, &amount); err != nil {
		t.Fatalf("checkout pricing: %v", err)
	}
	if !decimal.RequireFromString(discount).Equal(decimal.RequireFromString(gross).Mul(decimal.RequireFromString("0.10"))) {
		t.Fatalf("discount %s is not 10%% of %s", discount, gross)
	}
}

func TestActivateSubscriptionCheckout(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "activate@sewio.test", "SuperSecret123", "Activate Owner", "Activate Works")
	tenantID := registered.Data.ActiveTenant.ID
	var planID string
	if err := env.pool.QueryRow(t.Context(), `SELECT id FROM plans WHERE code='growth'`).Scan(&planID); err != nil {
		t.Fatalf("plan: %v", err)
	}
	var checkoutID string
	if err := env.pool.QueryRow(t.Context(), `
		INSERT INTO subscription_checkouts (tenant_id, plan_id, gross_amount, amount, currency, status)
		VALUES ($1,$2,100,100,'INR','pending') RETURNING id`, tenantID, planID).Scan(&checkoutID); err != nil {
		t.Fatalf("checkout: %v", err)
	}
	api := &API{pool: env.pool}
	if err := api.activateSubscriptionCheckout(t.Context(), tenantID, checkoutID, "provider-123"); err != nil {
		t.Fatalf("activate: %v", err)
	}
	var status, subStatus string
	if err := env.pool.QueryRow(t.Context(), `SELECT status FROM subscription_checkouts WHERE id=$1`, checkoutID).Scan(&status); err != nil {
		t.Fatalf("checkout status: %v", err)
	}
	if err := env.pool.QueryRow(t.Context(), `SELECT status FROM subscriptions WHERE tenant_id=$1`, tenantID).Scan(&subStatus); err != nil {
		t.Fatalf("subscription status: %v", err)
	}
	if status != "paid" || subStatus != "active" {
		t.Fatalf("activation failed: checkout=%s subscription=%s", status, subStatus)
	}
}
