package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPaymentRefundsPartialAndProviderGate(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "refund@sewio.test", "SuperSecret123", "Refund Owner", "Refund Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Refund Buyer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)
	today := time.Now().Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerOut.Data.ID, "invoice_date": today, "due_date": today,
		"lines": []map[string]any{{"description": "Fabric", "quantity": "10", "unit": "m",
			"unit_rate": "100", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &invoiceOut)
	resp, _ = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue: %d", resp.StatusCode)
	}
	var attemptID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO payment_attempts
			(tenant_id, invoice_id, provider, provider_order_id, amount, currency, status)
		VALUES ($1,$2,'razorpay','pay-refund-1',1000,'INR','paid') RETURNING id`,
		tenantID, invoiceOut.Data.ID).Scan(&attemptID); err != nil {
		t.Fatalf("attempt: %v", err)
	}
	api := &API{pool: env.pool}
	if err := api.settleInvoicePayment(ctx, tenantID, attemptID, invoiceOut.Data.ID, "razorpay", "pay-refund-1"); err != nil {
		t.Fatalf("settle: %v", err)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/payment-refunds", token, map[string]any{
		"payment_attempt_id": attemptID, "amount": "300", "reason": "Damaged goods",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("refund: %d %s", resp.StatusCode, body)
	}
	var refundOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &refundOut)
	// No payment provider: submission is gated.
	resp, body = env.do(t, http.MethodPost, "/api/v1/payment-refunds/"+refundOut.Data.ID+"/submit", token, map[string]any{})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "PAYMENT_PROVIDER_NOT_CONFIGURED") {
		t.Fatalf("submit without provider: %d %s", resp.StatusCode, body)
	}
	// Completing the refund reduces the invoice paid amount.
	resp, body = env.do(t, http.MethodPost, "/api/v1/payment-refunds/"+refundOut.Data.ID+"/complete", token,
		map[string]any{"status": "processed", "provider_refund_id": "rfnd_1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("complete refund: %d %s", resp.StatusCode, body)
	}
	var paid, status string
	if err := env.pool.QueryRow(ctx, `
		SELECT amount_paid::text, status FROM sales_invoices WHERE tenant_id=$1 AND id=$2`,
		tenantID, invoiceOut.Data.ID).Scan(&paid, &status); err != nil {
		t.Fatalf("invoice after refund: %v", err)
	}
	if paid != "700.0000" || status != "partially_paid" {
		t.Fatalf("paid=%s status=%s", paid, status)
	}
	// Over-refund is rejected using the remaining refundable balance.
	resp, body = env.do(t, http.MethodPost, "/api/v1/payment-refunds", token, map[string]any{
		"payment_attempt_id": attemptID, "amount": "800", "reason": "Too much",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "OUT_OF_RANGE") {
		t.Fatalf("over-refund: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/payment-refunds?invoice_id="+invoiceOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"processed"`) {
		t.Fatalf("list refunds: %d %s", resp.StatusCode, body)
	}
}
