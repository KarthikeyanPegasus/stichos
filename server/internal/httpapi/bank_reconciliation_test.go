package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestBankStatementImportAutoMatchAndIgnore(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "bank@sewio.test", "SuperSecret123", "Bank Owner", "Bank Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Bank Buyer"})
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
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO customer_receipts (tenant_id, receipt_number, customer_id, receipt_date, amount, method, status)
		VALUES ($1,'RCPT-BANK-1',$2,$3,500,'bank_transfer','posted')`,
		tenantID, customerOut.Data.ID, today); err != nil {
		t.Fatalf("receipt: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO expenses (tenant_id, expense_number, expense_date, category, description, amount, status)
		VALUES ($1,'EXP-BANK-1',$2,'rent','Shop rent',200,'approved')`, tenantID, today); err != nil {
		t.Fatalf("expense: %v", err)
	}

	csv := "date,description,reference,debit,credit,balance\n" +
		today + ",Customer transfer,RCPT-BANK-1,,500,1500\n" +
		today + ",Rent payment,EXP-BANK-1,200,,1300\n" +
		today + ",Bank charges,CHG-1,50,,1250\n"
	resp, body = env.do(t, http.MethodPost, "/api/v1/bank-statements", token, map[string]any{
		"account_name": "HDFC Current", "file_name": "hdfc.csv", "csv": csv,
		"statement_from": today, "statement_to": today,
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"line_count":3`) {
		t.Fatalf("import: %d %s", resp.StatusCode, body)
	}
	var importOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &importOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/bank-statements/"+importOut.Data.ID+"/auto-match", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"matched":2`) {
		t.Fatalf("auto-match: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/bank-statements/"+importOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusOK || strings.Count(string(body), `"status":"matched"`) != 2 ||
		!strings.Contains(string(body), "Bank charges") {
		t.Fatalf("lines: %d %s", resp.StatusCode, body)
	}
	var linesOut struct {
		Data []bankStatementLine `json:"data"`
	}
	_ = json.Unmarshal(body, &linesOut)
	unmatchedID := ""
	for _, line := range linesOut.Data {
		if line.Status == "unmatched" {
			unmatchedID = line.ID
		}
	}
	if unmatchedID == "" {
		t.Fatal("unmatched line missing")
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/bank-lines/"+unmatchedID+"/ignore", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "ignored") {
		t.Fatalf("ignore: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/bank-statements", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "HDFC Current") ||
		!strings.Contains(string(body), `"matched_count":2`) {
		t.Fatalf("list statements: %d %s", resp.StatusCode, body)
	}
}
