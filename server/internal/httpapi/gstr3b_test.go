package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGSTR3BOutwardITCAndNetPayable(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "gstr3b@sewio.test", "SuperSecret123", "GSTR Owner", "GSTR3B Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPut, "/api/v1/settings/preferences", token, map[string]any{
		"gst.state_code": "33",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preferences: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "GSTR Buyer", "customer_type": "business", "gstin": "33AAACS1234A1Z5",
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
		"lines": []map[string]any{{"description": "Fabric", "hsn_code": "5208", "quantity": "100",
			"unit": "m", "unit_rate": "10", "tax_rate": "18"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &invoiceOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/suppliers", token, map[string]any{
		"name": "GSTR Supplier", "gstin": "33AAACS9999A1Z5",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("supplier: %d %s", resp.StatusCode, body)
	}
	var supplierOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &supplierOut)
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO supplier_bills
			(tenant_id, bill_number, supplier_id, bill_date, due_date, status, subtotal, tax_total, grand_total)
		VALUES ($1,'SUP-GSTR-1',$2,$3,$4,'approved',500,90,590)`,
		tenantID, supplierOut.Data.ID, today, today); err != nil {
		t.Fatalf("supplier bill: %v", err)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/gstr3b?from="+today+"&to="+today, token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("gstr3b: %d %s", resp.StatusCode, body)
	}
	var reportOut struct {
		Data gstr3bReport `json:"data"`
	}
	_ = json.Unmarshal(body, &reportOut)
	report := reportOut.Data
	if report.Outward.TaxableValue != "1000.0000" || report.Outward.CGST != "90.0000" ||
		report.Outward.SGST != "90.0000" || report.Outward.IGST != "0.0000" {
		t.Fatalf("outward: %+v", report.Outward)
	}
	if report.ITC.TaxableValue != "500.00" || report.ITC.CGST != "45.00" ||
		report.ITC.SGST != "45.00" {
		t.Fatalf("ITC: %+v", report.ITC)
	}
	if report.NetPayable.CGST != "45.00" || report.NetPayable.SGST != "45.00" {
		t.Fatalf("net payable: %+v", report.NetPayable)
	}
	resp, body = env.do(t, http.MethodGet,
		"/api/v1/reports/gstr3b?from="+today+"&to="+today+"&format=csv", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "4_input_tax_credit") ||
		!strings.Contains(string(body), "net_tax_payable") {
		t.Fatalf("gstr3b csv: %d %s", resp.StatusCode, body)
	}
}
