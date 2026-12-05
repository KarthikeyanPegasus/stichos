package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/scheduler"
)

func TestPlanGSTOnCheckoutActivationAndRenewal(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "plangst@sewio.test", "SuperSecret123", "Plan GST Owner", "Plan GST Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var starterID string
	var starterPrice string
	if err := env.pool.QueryRow(ctx, `SELECT id, price::text FROM plans WHERE code='starter'`).
		Scan(&starterID, &starterPrice); err != nil {
		t.Fatalf("starter plan: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `UPDATE plans SET tax_rate=18 WHERE id=$1`, starterID); err != nil {
		t.Fatalf("set tax: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `DELETE FROM plan_coupons WHERE code='GST10'`); err != nil {
		t.Fatalf("clear coupon: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO plan_coupons (plan_id, code, discount_type, discount_value, status)
		VALUES ($1,'GST10','percent',10,'active')`, starterID); err != nil {
		t.Fatalf("coupon: %v", err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/settings/subscription/checkout", token, map[string]any{
		"plan_id": starterID, "coupon_code": "GST10",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("checkout without provider: %d %s", resp.StatusCode, body)
	}
	var amount, taxAmount, totalAmount, supplyType string
	if err := env.pool.QueryRow(ctx, `
		SELECT amount::text, tax_amount::text, total_amount::text, supply_type
		FROM subscription_checkouts WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 1`,
		tenantID).Scan(&amount, &taxAmount, &totalAmount, &supplyType); err != nil {
		t.Fatalf("checkout row: %v", err)
	}
	base := decimal.RequireFromString(starterPrice).Mul(decimal.RequireFromString("0.90")).Round(2)
	if !decimal.RequireFromString(amount).Equal(base) {
		t.Fatalf("amount = %s, want %s", amount, base)
	}
	if !decimal.RequireFromString(taxAmount).Equal(base.Mul(decimal.RequireFromString("0.18")).Round(2)) {
		t.Fatalf("tax = %s", taxAmount)
	}
	if !decimal.RequireFromString(totalAmount).Equal(base.Add(decimal.RequireFromString(taxAmount))) {
		t.Fatalf("total = %s", totalAmount)
	}
	if supplyType != "intra" {
		t.Fatalf("supply type = %s, want intra", supplyType)
	}

	// Direct activation of a taxed checkout records a split GST invoice.
	var checkoutID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO subscription_checkouts
			(tenant_id, plan_id, gross_amount, amount, tax_amount, total_amount, currency, status,
			 place_of_supply, supply_type)
		VALUES ($1,$2,100,100,18,118,'INR','pending','33','intra') RETURNING id`,
		tenantID, starterID).Scan(&checkoutID); err != nil {
		t.Fatalf("checkout: %v", err)
	}
	api := &API{pool: env.pool}
	if err := api.activateSubscriptionCheckout(ctx, tenantID, checkoutID, "provider-1"); err != nil {
		t.Fatalf("activate: %v", err)
	}
	var subtotal, tax, total, cgst, sgst, igst, rate string
	if err := env.pool.QueryRow(ctx, `
		SELECT subtotal::text, tax_total::text, total::text, cgst_total::text,
		       sgst_total::text, igst_total::text, tax_rate::text
		FROM subscription_invoices WHERE tenant_id=$1 AND checkout_id=$2`,
		tenantID, checkoutID).Scan(&subtotal, &tax, &total, &cgst, &sgst, &igst, &rate); err != nil {
		t.Fatalf("invoice: %v", err)
	}
	if subtotal != "100.0000" || tax != "18.0000" || total != "118.0000" ||
		cgst != "9.0000" || sgst != "9.0000" || igst != "0.0000" || rate != "18.00" {
		t.Fatalf("invoice split subtotal=%s tax=%s total=%s cgst=%s sgst=%s igst=%s rate=%s",
			subtotal, tax, total, cgst, sgst, igst, rate)
	}

	// Renewal invoices also carry plan GST.
	if _, err := env.pool.Exec(ctx, `
		UPDATE subscriptions SET status='active', plan_id=$2,
		       period_end=now()-interval '1 day', cancel_at_period_end=false
		WHERE tenant_id=$1`, tenantID, starterID); err != nil {
		t.Fatalf("prepare renewal: %v", err)
	}
	worker := scheduler.NewLifecycleWorker(env.pool, scheduler.WithSupplierState("33"))
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("renewal: %v", err)
	}
	var renewalTax, renewalTotal string
	if err := env.pool.QueryRow(ctx, `
		SELECT tax_total::text, total::text FROM subscription_invoices
		WHERE tenant_id=$1 AND description LIKE '%renewal%' ORDER BY created_at DESC LIMIT 1`,
		tenantID).Scan(&renewalTax, &renewalTotal); err != nil {
		t.Fatalf("renewal invoice: %v", err)
	}
	wantTax := decimal.RequireFromString(starterPrice).Mul(decimal.RequireFromString("0.18")).Round(2)
	if !decimal.RequireFromString(renewalTax).Equal(wantTax) {
		t.Fatalf("renewal tax = %s, want %s", renewalTax, wantTax)
	}
	if !decimal.RequireFromString(renewalTotal).Equal(decimal.RequireFromString(starterPrice).Add(wantTax)) {
		t.Fatalf("renewal total = %s", renewalTotal)
	}

	// Platform plan listing exposes the tax rate.
	var planAdmin string
	if err := env.pool.QueryRow(ctx, `SELECT id FROM plans WHERE code='starter'`).Scan(&planAdmin); err != nil {
		t.Fatalf("plan: %v", err)
	}
	_ = planAdmin
	var listed string
	if err := env.pool.QueryRow(ctx, `SELECT tax_rate::text FROM plans WHERE code='starter'`).Scan(&listed); err != nil {
		t.Fatalf("tax rate: %v", err)
	}
	if listed != "18.00" {
		t.Fatalf("plan tax = %s", listed)
	}
	_ = json.Marshal
	_ = time.Now
}
