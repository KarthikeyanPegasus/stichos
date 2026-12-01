package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestTenantPreferencesNumberingAndWorkCenters(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "config@sewio.test", "SuperSecret123", "Config Owner", "Config Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodGet, "/api/v1/settings/preferences", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preferences: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/preferences", token, map[string]any{
		"unknown.key": "x",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unknown preference: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/preferences", token, map[string]any{
		"billing.invoice_terms":            "Payment due within 15 days.",
		"billing.invoice_footer":           "Configured footer",
		"production.entry_requires_worker": true,
		"notifications.digest":             "weekly",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update preferences: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/preferences", token, nil)
	if !strings.Contains(string(body), "Payment due within 15 days.") ||
		!strings.Contains(string(body), `"production.entry_requires_worker":true`) {
		t.Fatalf("preferences read: %d %s", resp.StatusCode, body)
	}

	// Numbering configuration is applied by the next document.
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/numbering/invoice", token, map[string]any{
		"prefix": "BILL-", "suffix": "-X", "padding": 4, "reset_policy": "yearly",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("numbering update: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/numbering", token, nil)
	if !strings.Contains(string(body), `"document_type":"invoice"`) ||
		!strings.Contains(string(body), `"prefix":"BILL-"`) {
		t.Fatalf("numbering list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Config Customer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data customer `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerOut.Data.ID, "invoice_date": time.Now().Format("2006-01-02"),
		"due_date": time.Now().AddDate(0, 0, 30).Format("2006-01-02"),
		"lines":    []map[string]string{{"description": "Configured invoice", "quantity": "1", "unit_rate": "100", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &invoiceOut)
	if invoiceOut.Data.InvoiceNumber != "BILL-0001-X" {
		t.Fatalf("configured invoice number = %q", invoiceOut.Data.InvoiceNumber)
	}
	if invoiceOut.Data.Terms == nil || *invoiceOut.Data.Terms != "Payment due within 15 days." {
		t.Fatalf("invoice terms = %v", invoiceOut.Data.Terms)
	}

	// Production entries now require a worker.
	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders", token, map[string]any{
		"description": "Config work order", "target_quantity": "10",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("work order: %d %s", resp.StatusCode, body)
	}
	var woOut struct {
		Data workOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &woOut)
	for _, action := range []string{"release", "start"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders/"+woOut.Data.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", action, resp.StatusCode, body)
		}
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/production-entries", token, map[string]any{
		"work_order_id": woOut.Data.ID, "production_date": time.Now().Format("2006-01-02"),
		"input_quantity": "1", "good_quantity": "1",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "worker_id") {
		t.Fatalf("worker requirement: %d %s", resp.StatusCode, body)
	}

	// Work center update and delete.
	resp, body = env.do(t, http.MethodPost, "/api/v1/work-centers", token, map[string]any{
		"code": "WC1", "name": "Cutting center", "capacity_per_day": "100",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("work center: %d %s", resp.StatusCode, body)
	}
	var wcOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &wcOut)
	resp, body = env.do(t, http.MethodPatch, "/api/v1/work-centers/"+wcOut.Data.ID, token, map[string]any{
		"name": "Cutting center A", "capacity_per_day": "150", "capacity_unit": "pcs", "status": "inactive",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update work center: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/work-centers/"+wcOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete work center: %d %s", resp.StatusCode, body)
	}
}
