package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestPlatformRazorpayConfigAndPlanActivationWebhook(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	tenant := env.register(t, "plan-buyer@sewio.test", "SuperSecret123", "Plan Buyer", "Plan Buyer Works")
	admin := env.register(t, "payments-admin@sewio.test", "SuperSecret123", "Payments Admin", "Payments Admin Works")
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("grant platform admin: %v", err)
	}
	t.Cleanup(func() {
		_, _ = env.pool.Exec(context.Background(), `
			UPDATE platform_payment_providers SET enabled=FALSE, config='{}'::jsonb WHERE provider='razorpay'`)
	})
	ctx := t.Context()

	resp, _ := env.do(t, http.MethodGet, "/api/v1/platform/payments/razorpay", tenant.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin payment settings = %d, want 403", resp.StatusCode)
	}

	resp, body := env.do(t, http.MethodPut, "/api/v1/platform/payments/razorpay", admin.Data.SessionToken, map[string]any{
		"enabled": true, "key_id": "rzp_test_platform", "key_secret": "platform-secret",
		"webhook_secret": "platform-webhook-secret",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"enabled":true`) ||
		!strings.Contains(string(body), `"key_secret_set":true`) || !strings.Contains(string(body), `"webhook_secret_set":true`) {
		t.Fatalf("save razorpay: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), "platform-secret") || strings.Contains(string(body), "platform-webhook-secret") {
		t.Fatalf("secrets leaked in response: %s", body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/payments/razorpay", admin.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), "platform-secret") ||
		!strings.Contains(string(body), "/api/v1/webhooks/payments/razorpay") {
		t.Fatalf("get razorpay: %d %s", resp.StatusCode, body)
	}

	var planID string
	if err := env.pool.QueryRow(ctx, `SELECT id FROM plans WHERE code='growth'`).Scan(&planID); err != nil {
		t.Fatalf("growth plan: %v", err)
	}
	var checkoutID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO subscription_checkouts
			(tenant_id, plan_id, gross_amount, discount_amount, amount, tax_amount, total_amount,
			 currency, status, place_of_supply, supply_type)
		VALUES ($1,$2,100,0,100,18,118,'INR','pending','33','intra') RETURNING id`,
		tenant.Data.ActiveTenant.ID, planID).Scan(&checkoutID); err != nil {
		t.Fatalf("checkout: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO payment_attempts
			(tenant_id, subscription_checkout_id, provider, provider_order_id, amount, currency, status)
		VALUES ($1,$2,'razorpay','plink_test_platform_1',118,'INR','pending')`,
		tenant.Data.ActiveTenant.ID, checkoutID); err != nil {
		t.Fatalf("payment attempt: %v", err)
	}

	payload := []byte(`{"event":"payment_link.paid","payload":{"payment_link":{"entity":{"id":"plink_test_platform_1","status":"paid"}}}}`)
	mac := hmac.New(sha256.New, []byte("platform-webhook-secret"))
	mac.Write(payload)
	signature := hex.EncodeToString(mac.Sum(nil))
	req, err := http.NewRequest(http.MethodPost, env.server.URL+"/api/v1/webhooks/payments/razorpay", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("webhook request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Razorpay-Signature", signature)
	webhookResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("webhook: %v", err)
	}
	defer webhookResp.Body.Close()
	webhookBody, _ := io.ReadAll(webhookResp.Body)
	if webhookResp.StatusCode != http.StatusOK {
		t.Fatalf("webhook status = %d, body %s", webhookResp.StatusCode, webhookBody)
	}

	var planCode, subscriptionStatus, checkoutStatus string
	if err := env.pool.QueryRow(ctx, `
		SELECT p.code, s.status FROM subscriptions s JOIN plans p ON p.id=s.plan_id
		WHERE s.tenant_id=$1 ORDER BY s.created_at DESC LIMIT 1`,
		tenant.Data.ActiveTenant.ID).Scan(&planCode, &subscriptionStatus); err != nil {
		t.Fatalf("subscription: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT status FROM subscription_checkouts WHERE id=$1`, checkoutID).Scan(&checkoutStatus); err != nil {
		t.Fatalf("checkout status: %v", err)
	}
	if planCode != "growth" || subscriptionStatus != "active" || checkoutStatus != "paid" {
		t.Fatalf("activation plan=%s status=%s checkout=%s", planCode, subscriptionStatus, checkoutStatus)
	}
}
