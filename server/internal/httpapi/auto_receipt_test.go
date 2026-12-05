package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestAutomaticReceiptAllocationFromPaymentWebhook(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "autoreceipt@sewio.test", "SuperSecret123", "Auto Receipt Owner", "Auto Receipt Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Paying Buyer"})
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
			"unit_rate": "100", "tax_rate": "18"}},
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
			(tenant_id, invoice_id, provider, provider_order_id, amount, currency, status, created_by)
		VALUES ($1,$2,'razorpay','order-auto-1',500,'INR','paid',$3) RETURNING id`,
		tenantID, invoiceOut.Data.ID, reg.Data.User.ID).Scan(&attemptID); err != nil {
		t.Fatalf("attempt: %v", err)
	}

	api := &API{pool: env.pool}
	if err := api.settleInvoicePayment(ctx, tenantID, attemptID, invoiceOut.Data.ID, "razorpay", "order-auto-1"); err != nil {
		t.Fatalf("settle: %v", err)
	}
	// Idempotent: a repeated webhook does not create a second receipt.
	if err := api.settleInvoicePayment(ctx, tenantID, attemptID, invoiceOut.Data.ID, "razorpay", "order-auto-1"); err != nil {
		t.Fatalf("settle repeat: %v", err)
	}
	var receipts, allocations int
	var amountPaid, status string
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM customer_receipts WHERE tenant_id=$1 AND invoice_id IS NULL
		AND reference='order-auto-1'`, tenantID).Scan(&receipts); err != nil {
		_ = err
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM receipt_allocations WHERE tenant_id=$1 AND invoice_id=$2`,
		tenantID, invoiceOut.Data.ID).Scan(&allocations); err != nil {
		t.Fatalf("allocations: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT amount_paid::text, status FROM sales_invoices WHERE tenant_id=$1 AND id=$2`,
		tenantID, invoiceOut.Data.ID).Scan(&amountPaid, &status); err != nil {
		t.Fatalf("invoice: %v", err)
	}
	var receiptID *string
	if err := env.pool.QueryRow(ctx, `SELECT receipt_id::text FROM payment_attempts WHERE id=$1`, attemptID).Scan(&receiptID); err != nil {
		t.Fatalf("attempt receipt: %v", err)
	}
	var auditRows int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='receipt.auto_allocated'`,
		tenantID).Scan(&auditRows); err != nil {
		t.Fatalf("audit: %v", err)
	}
	if allocations != 1 || amountPaid != "500.0000" || status != "partially_paid" || receiptID == nil || auditRows != 1 {
		t.Fatalf("allocations=%d paid=%s status=%s receipt=%v audit=%d", allocations, amountPaid, status, receiptID, auditRows)
	}

	// A second attempt settles the remainder and marks the invoice paid.
	var attempt2 string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO payment_attempts
			(tenant_id, invoice_id, provider, provider_order_id, amount, currency, status, created_by)
		VALUES ($1,$2,'stripe','pi-auto-2',680,'INR','paid',$3) RETURNING id`,
		tenantID, invoiceOut.Data.ID, reg.Data.User.ID).Scan(&attempt2); err != nil {
		t.Fatalf("attempt2: %v", err)
	}
	if err := api.settleInvoicePayment(ctx, tenantID, attempt2, invoiceOut.Data.ID, "stripe", "pi-auto-2"); err != nil {
		t.Fatalf("settle remainder: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT amount_paid::text, status FROM sales_invoices WHERE tenant_id=$1 AND id=$2`,
		tenantID, invoiceOut.Data.ID).Scan(&amountPaid, &status); err != nil {
		t.Fatalf("invoice after remainder: %v", err)
	}
	if amountPaid != "1180.0000" || status != "paid" {
		t.Fatalf("paid=%s status=%s", amountPaid, status)
	}
}
