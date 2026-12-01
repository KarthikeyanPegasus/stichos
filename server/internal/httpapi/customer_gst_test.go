package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestCustomerGSTPreferenceControlsInvoiceTax(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "gst@sewio.test", "SuperSecret123", "GST Owner", "GST Works")
	token := registered.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Exempt Buyer", "gstin": "33AAACS1234A1Z5", "gst_applicable": false,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data customer `json:"data"`
	}
	if err := json.Unmarshal(body, &customerOut); err != nil {
		t.Fatalf("decode customer: %v", err)
	}
	if customerOut.Data.GSTApplicable {
		t.Fatalf("gst_applicable = true, want false")
	}
	customerID := customerOut.Data.ID

	today := time.Now().Format("2006-01-02")
	due := time.Now().AddDate(0, 0, 15).Format("2006-01-02")

	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id":  customerID,
		"invoice_date": today,
		"due_date":     due,
		"lines": []map[string]string{{
			"description": "Job work", "quantity": "2", "unit": "pcs",
			"unit_rate": "100", "tax_rate": "18",
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	if err := json.Unmarshal(body, &invoiceOut); err != nil {
		t.Fatalf("decode invoice: %v", err)
	}
	if !decimal.RequireFromString(invoiceOut.Data.TaxTotal).IsZero() {
		t.Fatalf("tax_total = %s, want 0", invoiceOut.Data.TaxTotal)
	}
	if !decimal.RequireFromString(invoiceOut.Data.GrandTotal).Equal(decimal.RequireFromString("200")) {
		t.Fatalf("grand_total = %s, want 200", invoiceOut.Data.GrandTotal)
	}
	if len(invoiceOut.Data.Lines) != 1 || !decimal.RequireFromString(invoiceOut.Data.Lines[0].TaxRate).IsZero() {
		t.Fatalf("line tax rate = %+v, want 0", invoiceOut.Data.Lines)
	}

	// Turning GST back on restores tax for new invoices.
	resp, body = env.do(t, http.MethodPatch, "/api/v1/customers/"+customerID, token, map[string]any{
		"version": customerOut.Data.Version, "gst_applicable": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update customer: %d %s", resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, &customerOut); err != nil {
		t.Fatalf("decode updated customer: %v", err)
	}
	if !customerOut.Data.GSTApplicable {
		t.Fatalf("gst_applicable = false after update, want true")
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id":  customerID,
		"invoice_date": today,
		"due_date":     due,
		"lines": []map[string]string{{
			"description": "Job work", "quantity": "2", "unit": "pcs",
			"unit_rate": "100", "tax_rate": "18",
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create taxed invoice: %d %s", resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, &invoiceOut); err != nil {
		t.Fatalf("decode taxed invoice: %v", err)
	}
	if !decimal.RequireFromString(invoiceOut.Data.TaxTotal).Equal(decimal.RequireFromString("36")) {
		t.Fatalf("tax_total = %s, want 36", invoiceOut.Data.TaxTotal)
	}
}
