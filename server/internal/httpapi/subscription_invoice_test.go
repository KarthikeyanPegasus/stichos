package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestTenantSubscriptionInvoiceDetailPDFAndEmail(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "subinvoice@sewio.test", "SuperSecret123", "Invoice Owner", "Invoice Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var subscriptionID string
	if err := env.pool.QueryRow(ctx, `SELECT id FROM subscriptions WHERE tenant_id=$1 LIMIT 1`, tenantID).Scan(&subscriptionID); err != nil {
		t.Fatal(err)
	}
	var invoiceID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO subscription_invoices
			(tenant_id, subscription_id, invoice_number, period_start, period_end, description,
			 subtotal, tax_total, total, currency, status, tax_rate, cgst_total, sgst_total,
			 igst_total, place_of_supply, supply_type)
		VALUES ($1,$2,'SAS-TEST-1',now()-interval '30 days',now(),'Sewio Growth subscription',
		        1000,180,1180,'INR','issued',18,90,90,0,'33','intra') RETURNING id`,
		tenantID, subscriptionID).Scan(&invoiceID); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/settings/subscription/invoices/"+invoiceID, token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("detail: %d %s", resp.StatusCode, body)
	}
	var detail struct {
		Data subscriptionInvoiceDetail `json:"data"`
	}
	if err := json.Unmarshal(body, &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Data.InvoiceNumber != "SAS-TEST-1" || detail.Data.CGSTTotal != "90.0000" ||
		detail.Data.SGSTTotal != "90.0000" || detail.Data.Total != "1180.0000" ||
		detail.Data.SupplyType != "intra" || detail.Data.PeriodStart == nil {
		t.Fatalf("detail = %+v", detail.Data)
	}

	req, _ := http.NewRequest(http.MethodGet,
		env.server.URL+"/api/v1/settings/subscription/invoices/"+invoiceID+"/pdf", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(response.Header.Get("Content-Type"), "application/pdf") {
		t.Fatalf("pdf: %d %s", response.StatusCode, response.Header.Get("Content-Type"))
	}
	buf := make([]byte, 5)
	_, _ = response.Body.Read(buf)
	if string(buf) != "%PDF-" {
		t.Fatalf("pdf header = %q", buf)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/subscription/invoices/"+invoiceID+"/email", token,
		map[string]any{"email": "billing@example.test"})
	if resp.StatusCode != http.StatusAccepted || !strings.Contains(string(body), `"status":"queued"`) {
		t.Fatalf("email: %d %s", resp.StatusCode, body)
	}
	var emailedTo, emailStatus string
	var queued int
	if err := env.pool.QueryRow(ctx, `
		SELECT emailed_to::text, email_status FROM subscription_invoices WHERE tenant_id=$1 AND id=$2`,
		tenantID, invoiceID).Scan(&emailedTo, &emailStatus); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM buyer_email_outbox WHERE tenant_id=$1 AND template_key='tenant.subscription_invoice'
		  AND to_email='billing@example.test'`, tenantID).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if emailedTo != "billing@example.test" || emailStatus != "queued" || queued != 1 {
		t.Fatalf("emailed_to=%s status=%s queued=%d", emailedTo, emailStatus, queued)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/subscription/invoices", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "SAS-TEST-1") ||
		!strings.Contains(string(body), `"cgst_total":"90.0000"`) {
		t.Fatalf("list: %d %s", resp.StatusCode, body)
	}
}
