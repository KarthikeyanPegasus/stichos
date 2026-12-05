package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestInvoiceTemplatesAndPDF(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "template@sewio.test", "SuperSecret123", "Template Owner", "Template Works")
	token := reg.Data.SessionToken
	today := time.Now().Format("2006-01-02")

	resp, body := env.do(t, http.MethodPost, "/api/v1/invoice-templates", token, map[string]any{
		"name": "Export invoice", "title": "EXPORT INVOICE", "show_bank": false,
		"terms": "Payment within 30 days.", "footer": "Export desk", "accent_color": "#112233",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create template: %d %s", resp.StatusCode, body)
	}
	var templateOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &templateOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/invoice-templates", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "EXPORT INVOICE") ||
		!strings.Contains(string(body), `"is_default":true`) {
		t.Fatalf("list templates: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Template Buyer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerOut.Data.ID, "invoice_date": today, "due_date": today,
		"lines": []map[string]any{{"description": "Fabric", "quantity": "10", "unit": "m",
			"unit_rate": "100", "tax_rate": "18"}},
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), templateOut.Data.ID) {
		t.Fatalf("invoice template: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &invoiceOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/invoices/"+invoiceOut.Data.ID+"/pdf", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("invoice PDF: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/invoice-templates/"+templateOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("delete default template = %d, want 409", resp.StatusCode)
	}
}
