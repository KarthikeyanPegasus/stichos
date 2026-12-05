package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCashFlowReport(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "cashflow@sewio.test", "SuperSecret123", "Cash Owner", "Cash Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Cash Buyer"})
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
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue: %d %s", resp.StatusCode, body)
	}
	var supplierID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO suppliers (tenant_id, code, name) VALUES ($1,'SUP-CASH','Cash Supplier') RETURNING id::text`,
		tenantID).Scan(&supplierID); err != nil {
		t.Fatalf("supplier: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO supplier_bills
			(tenant_id, bill_number, supplier_id, bill_date, due_date, status, subtotal, tax_total, grand_total)
		VALUES ($1,'BILL-CASH-1',$2,$3,$3,'approved',500,90,590)`, tenantID, supplierID, today); err != nil {
		t.Fatalf("bill: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO payroll_runs (tenant_id, period_start, period_end, status, total_amount)
		VALUES ($1,$2,$2,'posted',500)`, tenantID, today); err != nil {
		t.Fatalf("payroll: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO expenses (tenant_id, expense_number, expense_date, category, description, amount, status)
		VALUES ($1,'EXP-CASH-1',$2,'rent','Rent',100,'approved')`, tenantID, today); err != nil {
		t.Fatalf("expense: %v", err)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/cash-flow?from="+today+"&to="+today, token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cash flow: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data struct {
			Rows []struct {
				Date       string `json:"date"`
				Inflow     string `json:"inflow"`
				Outflow    string `json:"outflow"`
				Net        string `json:"net"`
				Cumulative string `json:"cumulative"`
			} `json:"rows"`
			Totals struct {
				Inflow  string `json:"inflow"`
				Outflow string `json:"outflow"`
				Net     string `json:"net"`
			} `json:"totals"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &out)
	if len(out.Data.Rows) != 1 {
		t.Fatalf("rows = %d", len(out.Data.Rows))
	}
	row := out.Data.Rows[0]
	if row.Inflow != "1180.00" || row.Outflow != "1190.00" || row.Net != "-10.00" ||
		row.Cumulative != "-10.00" || out.Data.Totals.Net != "-10.00" {
		t.Fatalf("cash flow row/totals: %+v / %+v", row, out.Data.Totals)
	}
	if !strings.Contains(string(body), `"opening_balance":"0.00"`) {
		t.Fatalf("opening balance missing: %s", body)
	}
}
