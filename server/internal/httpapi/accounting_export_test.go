package httpapi

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestAccountingExportCSVAndTallyXML(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "acct@sewio.test", "SuperSecret123", "Accounting Owner", "Accounting Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Ledger Buyer"})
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
		"lines": []map[string]any{{"description": "Fabric", "quantity": "10", "unit": "m",
			"unit_rate": "100", "tax_rate": "18"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &invoiceOut)
	resp, _ = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue: %d", resp.StatusCode)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO customer_receipts (tenant_id, receipt_number, customer_id, receipt_date, amount, status)
		VALUES ($1,'RCPT-ACCT-1',$2,$3,500,'posted')`, tenantID, customerOut.Data.ID, today); err != nil {
		t.Fatalf("receipt: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO expenses (tenant_id, expense_number, expense_date, category, description, amount, tax_amount, status)
		VALUES ($1,'EXP-ACCT-1',$2,'rent','Shop rent',200,18,'approved')`, tenantID, today); err != nil {
		t.Fatalf("expense: %v", err)
	}

	resp, body = env.do(t, http.MethodGet,
		"/api/v1/reports/accounting-export?from="+today+"&to="+today+"&format=csv", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("csv export: %d %s", resp.StatusCode, body)
	}
	records, err := csv.NewReader(strings.NewReader(string(body))).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(records) < 8 || records[0][0] != "date" {
		t.Fatalf("csv records = %d", len(records))
	}
	debit, credit := decimal.Zero, decimal.Zero
	for _, record := range records[1:] {
		debit = debit.Add(decimal.RequireFromString(record[5]))
		credit = credit.Add(decimal.RequireFromString(record[6]))
	}
	if !debit.Equal(credit) || debit.IsZero() {
		t.Fatalf("ledger out of balance: debit=%s credit=%s", debit, credit)
	}
	if !strings.Contains(string(body), "Sales") || !strings.Contains(string(body), "Expense - rent") {
		t.Fatalf("missing vouchers: %s", body)
	}

	resp, body = env.do(t, http.MethodGet,
		"/api/v1/reports/accounting-export?from="+today+"&to="+today+"&format=tally", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "<ENVELOPE>") ||
		!strings.Contains(string(body), `<VOUCHER VCHTYPE="Sales"`) ||
		!strings.Contains(string(body), "Ledger Buyer") {
		t.Fatalf("tally xml: %d %s", resp.StatusCode, body)
	}
	var auditRows int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='reports.exported'
		AND after_json->>'report'='accounting'`, tenantID).Scan(&auditRows); err != nil {
		t.Fatalf("audit: %v", err)
	}
	if auditRows != 2 {
		t.Fatalf("accounting export audits = %d", auditRows)
	}
}
