package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCustomerAdvancesAppliedToInvoices(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "advance@sewio.test", "SuperSecret123", "Advance Owner", "Advance Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Advance Buyer", "customer_type": "business",
	})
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
		"lines": []map[string]any{{"description": "Custom order", "quantity": "1",
			"unit_rate": "1000", "tax_rate": "0"}},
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

	resp, body = env.do(t, http.MethodPost, "/api/v1/customer-receipts", token, map[string]any{
		"customer_id": customerOut.Data.ID, "receipt_date": today, "amount": "600",
		"method": "bank_transfer", "advance": true, "notes": "Advance for custom order",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("advance: %d %s", resp.StatusCode, body)
	}
	var receiptOut struct {
		Data struct {
			ID            string `json:"id"`
			IsAdvance     bool   `json:"is_advance"`
			ReceiptNumber string `json:"receipt_number"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &receiptOut)
	if !receiptOut.Data.IsAdvance || receiptOut.Data.ID == "" {
		t.Fatalf("advance receipt: %s", body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/customer-receipts/advances?customer_id="+customerOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"available":"600.0000"`) ||
		!strings.Contains(string(body), `"is_advance":true`) {
		t.Fatalf("advances: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customer-receipts/"+receiptOut.Data.ID+"/apply-advance", token,
		map[string]any{"invoice_id": invoiceOut.Data.ID, "amount": "400"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apply 400: %d %s", resp.StatusCode, body)
	}
	var paid, status string
	if err := env.pool.QueryRow(ctx, `
		SELECT amount_paid::text, status FROM sales_invoices WHERE tenant_id=$1 AND id=$2`,
		tenantID, invoiceOut.Data.ID).Scan(&paid, &status); err != nil {
		t.Fatal(err)
	}
	if paid != "400.0000" || status != "partially_paid" {
		t.Fatalf("paid=%s status=%s", paid, status)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/customer-receipts/advances?customer_id="+customerOut.Data.ID, token, nil)
	if !strings.Contains(string(body), `"available":"200.0000"`) {
		t.Fatalf("remaining advance: %s", body)
	}
	// Cannot exceed the unapplied balance.
	resp, body = env.do(t, http.MethodPost, "/api/v1/customer-receipts/"+receiptOut.Data.ID+"/apply-advance", token,
		map[string]any{"invoice_id": invoiceOut.Data.ID, "amount": "300"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "OVER_ALLOCATED") {
		t.Fatalf("over-apply: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customer-receipts/"+receiptOut.Data.ID+"/apply-advance", token,
		map[string]any{"invoice_id": invoiceOut.Data.ID, "amount": "200"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apply remaining: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/customer-receipts/advances?customer_id="+customerOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), receiptOut.Data.ReceiptNumber) {
		t.Fatalf("fully applied advance still listed: %s", body)
	}
	var audits, events int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='payment.advance_applied'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE tenant_id=$1 AND event_key='payment.advance_applied'`, tenantID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if audits != 2 || events != 2 {
		t.Fatalf("audits=%d events=%d", audits, events)
	}
	// An advance cannot also carry allocations at creation.
	resp, body = env.do(t, http.MethodPost, "/api/v1/customer-receipts", token, map[string]any{
		"customer_id": customerOut.Data.ID, "receipt_date": today, "amount": "100",
		"advance":     true,
		"allocations": []map[string]string{{"invoice_id": invoiceOut.Data.ID, "amount": "100"}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "INVALID") {
		t.Fatalf("advance with allocation: %d %s", resp.StatusCode, body)
	}
}
