package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGSTGSTR1TaxSplitAndProviderGate(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "gst@sewio.test", "SuperSecret123", "GST Owner", "GST Works")
	token := registered.Data.SessionToken
	tenantID := registered.Data.ActiveTenant.ID
	ctx := t.Context()

	// Supplier is in Tamil Nadu (33); the buyer is in Maharashtra (27), so the
	// invoice is an inter-state supply and must attract IGST.
	resp, body := env.do(t, http.MethodPut, "/api/v1/settings/preferences", token, map[string]any{
		"gst.state_code": "33",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preferences: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Maharashtra Textiles", "customer_type": "business",
		"gstin": "27AAACS1234A1Z5", "gst_applicable": true,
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
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO customer_addresses (tenant_id, customer_id, address_type, line1, city, state_code, is_default)
		VALUES ($1,$2,'billing','Plot 1','Pune','27',true)`, tenantID, customerOut.Data.ID); err != nil {
		t.Fatalf("address: %v", err)
	}

	today := time.Now().Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerOut.Data.ID, "invoice_date": today, "due_date": today,
		"lines": []map[string]any{{
			"description": "Cotton fabric", "hsn_code": "5208", "quantity": "100",
			"unit": "m", "unit_rate": "10", "tax_rate": "18",
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &invoiceOut)
	inv := invoiceOut.Data
	if inv.SupplyType != "inter" || inv.IGSTTotal != "180.0000" || inv.CGSTTotal != "0.0000" {
		t.Fatalf("unexpected tax split: supply=%s igst=%s cgst=%s sgst=%s",
			inv.SupplyType, inv.IGSTTotal, inv.CGSTTotal, inv.SGSTTotal)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+inv.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/gstr1?from="+today+"&to="+today, token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("gstr1: %d %s", resp.StatusCode, body)
	}
	var gstr1Out struct {
		Data gstr1Report `json:"data"`
	}
	if err := json.Unmarshal(body, &gstr1Out); err != nil {
		t.Fatalf("gstr1 decode: %v", err)
	}
	gstr1 := gstr1Out.Data
	if len(gstr1.B2B) != 1 || gstr1.B2B[0].GSTIN != "27AAACS1234A1Z5" {
		t.Fatalf("b2b rows: %+v", gstr1.B2B)
	}
	if gstr1.B2B[0].IGST != "180.0000" || gstr1.Totals.IGST != "180.00" {
		t.Fatalf("igst totals: line=%s total=%s", gstr1.B2B[0].IGST, gstr1.Totals.IGST)
	}
	if len(gstr1.HSN) != 1 || gstr1.HSN[0].HSN != "5208" {
		t.Fatalf("hsn rows: %+v", gstr1.HSN)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/gstr1?from="+today+"&to="+today+"&format=csv", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "section,gstin") ||
		!strings.Contains(string(body), "27AAACS1234A1Z5") {
		t.Fatalf("gstr1 csv: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/tax-periods/close", token, map[string]any{
		"period_start": today, "period_end": today,
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"closed"`) {
		t.Fatalf("close period: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/tax-periods", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"closed"`) {
		t.Fatalf("list periods: %d %s", resp.StatusCode, body)
	}

	// No GSP credentials yet: submission must be refused with a clear code.
	resp, body = env.do(t, http.MethodGet, "/api/v1/gst/compliance-status", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"e_invoice_ready":false`) {
		t.Fatalf("compliance status: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/invoices/"+inv.ID+"/gst/e-invoice", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"configured":false`) ||
		!strings.Contains(string(body), `"igst":"180.0000"`) {
		t.Fatalf("e-invoice preview: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+inv.ID+"/gst/e-invoice/submit", token, map[string]any{})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "GST_PROVIDER_NOT_CONFIGURED") {
		t.Fatalf("e-invoice submit without provider: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/preferences", token, map[string]any{
		"gst.einvoice_provider": "cleartax", "gst.einvoice_client_id": "client",
		"gst.einvoice_client_secret": "secret",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("provider preferences: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+inv.ID+"/gst/e-invoice/submit", token, map[string]any{})
	if resp.StatusCode != http.StatusAccepted || !strings.Contains(string(body), `"status":"queued"`) {
		t.Fatalf("e-invoice submit: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/invoices/"+inv.ID+"/gst-submissions", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "e_invoice") {
		t.Fatalf("submissions: %d %s", resp.StatusCode, body)
	}
}
