package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestAccountingConnectorZohoAndQuickBooks(t *testing.T) {
	var mu sync.Mutex
	zohoJournals := []map[string]any{}
	quickBooksJournals := []map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/books/v3/journals":
			zohoJournals = append(zohoJournals, payload)
			_, _ = w.Write([]byte(`{"code":0,"message":"Journal entry created"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v3/company/realm-1/journalentry":
			quickBooksJournals = append(quickBooksJournals, payload)
			_, _ = w.Write([]byte(`{"JournalEntry":{"Id":"1"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "accounting@sewio.test", "SuperSecret123", "Accounting Owner", "Accounting Works")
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
		"lines": []map[string]any{{"description": "Consulting", "quantity": "1", "unit_rate": "1000", "tax_rate": "5"}},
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

	for provider, config := range map[string]map[string]string{
		"zoho_books": {"access_token": "zoho-token", "organization_id": "org-1", "base_url": server.URL},
		"quickbooks": {"access_token": "qb-token", "realm_id": "realm-1", "base_url": server.URL},
	} {
		resp, body = env.do(t, http.MethodPut, "/api/v1/settings/integrations/accounting/"+provider, token,
			map[string]any{"enabled": true, "config": config})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("save %s: %d %s", provider, resp.StatusCode, body)
		}
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/reports/accounting-export/push", token, map[string]any{
		"provider": "zoho_books", "from": today, "to": today, "dry_run": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dry run: %d %s", resp.StatusCode, body)
	}
	var dry struct {
		Data struct {
			Vouchers int      `json:"vouchers"`
			Unmapped []string `json:"unmapped_accounts"`
			Ready    bool     `json:"ready"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &dry)
	if dry.Data.Vouchers != 1 || dry.Data.Ready || len(dry.Data.Unmapped) < 3 {
		t.Fatalf("dry run data: %+v", dry.Data)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/reports/accounting-export/push", token, map[string]any{
		"provider": "zoho_books", "from": today, "to": today,
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unmapped push: %d %s", resp.StatusCode, body)
	}

	mappings := map[string]any{"mappings": []map[string]string{
		{"local_account": "Accounts Receivable", "external_account_id": "acc-ar", "external_name": "Debtors"},
		{"local_account": "Sales", "external_account_id": "acc-sales", "external_name": "Sales"},
		{"local_account": "GST Output", "external_account_id": "acc-gst", "external_name": "GST payable"},
	}}
	for _, provider := range []string{"zoho_books", "quickbooks"} {
		resp, body = env.do(t, http.MethodPut, "/api/v1/settings/integrations/accounting/"+provider+"/mappings", token, mappings)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("save %s mappings: %d %s", provider, resp.StatusCode, body)
		}
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/reports/accounting-export/push", token, map[string]any{
		"provider": "zoho_books", "from": today, "to": today,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("zoho push: %d %s", resp.StatusCode, body)
	}
	var pushOut struct {
		Data struct {
			Pushed  int `json:"pushed"`
			Failed  int `json:"failed"`
			Skipped int `json:"skipped"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &pushOut)
	if pushOut.Data.Pushed != 1 || pushOut.Data.Failed != 0 {
		t.Fatalf("zoho push: %+v", pushOut.Data)
	}
	if len(zohoJournals) != 1 {
		t.Fatalf("zoho journals = %d", len(zohoJournals))
	}
	debit, credit := decimal.Zero, decimal.Zero
	items := zohoJournals[0]["line_items"].([]any)
	for _, raw := range items {
		line := raw.(map[string]any)
		amount := decimal.RequireFromString(line["amount"].(string))
		if line["debit_or_credit"] == "debit" {
			debit = debit.Add(amount)
		} else {
			credit = credit.Add(amount)
		}
	}
	if len(items) != 3 || !debit.Equal(credit) || !debit.Equal(decimal.NewFromInt(1050)) {
		t.Fatalf("zoho lines=%d debit=%s credit=%s", len(items), debit, credit)
	}

	// Re-running skips vouchers already pushed.
	resp, body = env.do(t, http.MethodPost, "/api/v1/reports/accounting-export/push", token, map[string]any{
		"provider": "zoho_books", "from": today, "to": today,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("zoho second push: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &pushOut)
	if pushOut.Data.Pushed != 0 || pushOut.Data.Skipped != 1 {
		t.Fatalf("zoho second push: %+v", pushOut.Data)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/reports/accounting-export/push", token, map[string]any{
		"provider": "quickbooks", "from": today, "to": today,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("quickbooks push: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &pushOut)
	if pushOut.Data.Pushed != 1 || pushOut.Data.Failed != 0 || len(quickBooksJournals) != 1 {
		t.Fatalf("quickbooks push: %+v journals=%d", pushOut.Data, len(quickBooksJournals))
	}
	qbLines := quickBooksJournals[0]["Line"].([]any)
	qbDebit, qbCredit := decimal.Zero, decimal.Zero
	for _, raw := range qbLines {
		line := raw.(map[string]any)
		amount := decimal.RequireFromString(line["Amount"].(string))
		detail := line["JournalEntryLineDetail"].(map[string]any)
		if detail["PostingType"] == "Debit" {
			qbDebit = qbDebit.Add(amount)
		} else {
			qbCredit = qbCredit.Add(amount)
		}
	}
	if len(qbLines) != 3 || !qbDebit.Equal(qbCredit) {
		t.Fatalf("quickbooks lines=%d debit=%s credit=%s", len(qbLines), qbDebit, qbCredit)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/integrations/accounting/zoho_books/runs", token, nil)
	if resp.StatusCode != http.StatusOK || !containsString(string(body), `"status":"completed"`) {
		t.Fatalf("runs: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/integrations/accounting/zoho_books/mappings", token, nil)
	if resp.StatusCode != http.StatusOK || !containsString(string(body), "acc-ar") {
		t.Fatalf("mappings: %d %s", resp.StatusCode, body)
	}
	_ = tenantID
	_ = ctx
}

func containsString(haystack, needle string) bool {
	return len(haystack) >= len(needle) && stringContains(haystack, needle)
}
