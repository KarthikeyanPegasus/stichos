package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/sewio/sewio/internal/auth"
)

func TestBuyerPortalInvoicePDFDownload(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "portalpdf@sewio.test", "SuperSecret123", "Portal PDF Owner", "Portal PDF Works")
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var customerID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO customers (tenant_id, code, name, email, status)
		VALUES ($1,'CUS-PPDF','PDF Buyer','buyer@pdf.test','active') RETURNING id`, tenantID).Scan(&customerID); err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword("SuperSecret123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO customer_accounts (tenant_id, customer_id, email, password_hash, display_name)
		VALUES ($1,$2,'buyer@pdf.test',$3,'PDF Buyer')`, tenantID, customerID, hash); err != nil {
		t.Fatal(err)
	}
	var orderID, invoiceID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO sales_orders (tenant_id, order_number, customer_id, received_date, promised_delivery_date,
		  status, priority, currency, subtotal, tax_total, grand_total)
		VALUES ($1,'ORD-PPDF-1',$2,CURRENT_DATE,CURRENT_DATE+7,'confirmed','normal','INR',1000,0,1000)
		RETURNING id`, tenantID, customerID).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO sales_invoices (tenant_id, invoice_number, customer_id, order_id, invoice_date,
		  due_date, status, currency, customer_name, subtotal, tax_total, grand_total)
		VALUES ($1,'INV-PPDF-1',$2,$3,CURRENT_DATE,CURRENT_DATE+7,'issued','INR','PDF Buyer',1000,0,1000)
		RETURNING id`, tenantID, customerID, orderID).Scan(&invoiceID); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/public/portal/login", "", map[string]any{
		"email": "buyer@pdf.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("portal login: %d %s", resp.StatusCode, body)
	}
	token := ""
	for _, cookie := range resp.Cookies() {
		if cookie.Name == portalSessionCookie {
			token = cookie.Value
		}
	}
	if token == "" {
		t.Fatal("portal login did not set a session cookie")
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/portal/orders/"+orderID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "INV-PPDF-1") {
		t.Fatalf("portal order: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet,
		"/api/v1/public/portal/orders/"+orderID+"/invoices/"+invoiceID+"/pdf", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "application/pdf") {
		t.Fatalf("invoice pdf: %d %s", resp.StatusCode, body)
	}
	if !strings.HasPrefix(string(body), "%PDF-") {
		t.Fatalf("invoice pdf header = %q", string(body[:5]))
	}
	resp, _ = env.do(t, http.MethodGet,
		"/api/v1/public/portal/orders/"+orderID+"/invoices/00000000-0000-0000-0000-000000000000/pdf", token, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown invoice pdf = %d, want 404", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodGet,
		"/api/v1/public/portal/orders/"+orderID+"/invoices/"+invoiceID+"/pdf", "", nil)
	if resp.StatusCode == http.StatusOK {
		t.Fatal("unauthenticated portal invoice download succeeded")
	}
}
