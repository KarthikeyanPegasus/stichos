package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestTDSAndTCSWithholding(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "withhold@sewio.test", "SuperSecret123", "Withhold Owner", "Withhold Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodGet, "/api/v1/withholding/rules", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "206C1H") ||
		!strings.Contains(string(body), "194J") {
		t.Fatalf("rules: %d %s", resp.StatusCode, body)
	}
	var rulesOut struct {
		Data []withholdingRule `json:"data"`
	}
	_ = json.Unmarshal(body, &rulesOut)
	var professionalRuleID string
	for _, rule := range rulesOut.Data {
		if rule.Section == "194J" {
			professionalRuleID = rule.ID
		}
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/withholding/rules/"+professionalRuleID, token,
		map[string]any{"rate": "10", "enabled": true})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update rule: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "TCS Buyer"})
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
		"lines": []map[string]any{{"description": "Fabric", "quantity": "100", "unit": "m",
			"unit_rate": "10", "tax_rate": "18"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &invoiceOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/withholding", token,
		map[string]any{"section": "206C1H"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"tcs_amount":"1.0000"`) {
		t.Fatalf("apply TCS: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/suppliers", token, map[string]any{"name": "TDS Supplier"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("supplier: %d %s", resp.StatusCode, body)
	}
	var supplierOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &supplierOut)
	var billID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO supplier_bills
			(tenant_id, bill_number, supplier_id, bill_date, due_date, status, subtotal, tax_total, grand_total)
		VALUES ($1,'BILL-TDS-1',$2,$3,$3,'draft',10000,1800,11800) RETURNING id`,
		tenantID, supplierOut.Data.ID, today).Scan(&billID); err != nil {
		t.Fatalf("bill: %v", err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/supplier-bills/"+billID+"/withholding", token,
		map[string]any{"section": "194J"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"tds_amount":"1000.0000"`) ||
		!strings.Contains(string(body), `"net_payable":"10800.0000"`) {
		t.Fatalf("apply TDS: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/withholding?from="+today+"&to="+today, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"kind":"tcs"`) ||
		!strings.Contains(string(body), `"amount":"1.0000"`) || !strings.Contains(string(body), `"kind":"tds"`) ||
		!strings.Contains(string(body), `"amount":"1000.0000"`) {
		t.Fatalf("withholding report: %d %s", resp.StatusCode, body)
	}
}
