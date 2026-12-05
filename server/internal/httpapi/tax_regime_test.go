package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestMultiCountryTaxRegimes(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "taxregime@sewio.test", "SuperSecret123", "Tax Owner", "Tax Works")
	token := reg.Data.SessionToken
	ctx := t.Context()

	resp, body := env.do(t, http.MethodGet, "/api/v1/settings/tax-profile", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"regime":"india_gst"`) ||
		!strings.Contains(string(body), `"label":"GST"`) {
		t.Fatalf("default tax profile: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/preferences", token,
		map[string]any{"tax.regime": "uae_vat"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set regime: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/tax-profile", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"regime":"uae_vat"`) ||
		!strings.Contains(string(body), `"label":"VAT"`) {
		t.Fatalf("uae tax profile: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Dubai Buyer", "customer_type": "business", "gst_applicable": false,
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
		"lines": []map[string]any{{"description": "Consulting", "quantity": "1",
			"unit_rate": "1000", "tax_rate": "5"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &invoiceOut)
	if invoiceOut.Data.TaxTotal != "50.0000" || invoiceOut.Data.TaxRegime != "uae_vat" ||
		invoiceOut.Data.TaxLabel != "VAT" || invoiceOut.Data.CGSTTotal != "0.0000" ||
		invoiceOut.Data.SGSTTotal != "0.0000" || invoiceOut.Data.IGSTTotal != "0.0000" {
		t.Fatalf("uae invoice: %+v", invoiceOut.Data)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/tax-summary?from="+today+"&to="+today, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"regime":"uae_vat"`) ||
		!strings.Contains(string(body), `"tax_label":"VAT"`) ||
		!strings.Contains(string(body), `"output_tax":"50.0000"`) {
		t.Fatalf("tax summary: %d %s", resp.StatusCode, body)
	}

	// no_tax suppresses tax regardless of line rates.
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/preferences", token,
		map[string]any{"tax.regime": "no_tax"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set no_tax: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerOut.Data.ID, "invoice_date": today, "due_date": today,
		"lines": []map[string]any{{"description": "Zero tax", "quantity": "1",
			"unit_rate": "100", "tax_rate": "18"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("no-tax invoice: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &invoiceOut)
	if invoiceOut.Data.TaxTotal != "0.0000" || invoiceOut.Data.TaxRegime != "no_tax" {
		t.Fatalf("no-tax invoice: %+v", invoiceOut.Data)
	}

	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/preferences", token,
		map[string]any{"tax.regime": "mars_vat"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "INVALID") {
		t.Fatalf("unsupported regime: %d %s", resp.StatusCode, body)
	}
	var invoiceCount int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoices WHERE tenant_id=$1 AND tax_regime='uae_vat'`, reg.Data.ActiveTenant.ID).Scan(&invoiceCount); err != nil {
		t.Fatal(err)
	}
	if invoiceCount != 1 {
		t.Fatalf("uae invoices = %d", invoiceCount)
	}
}
