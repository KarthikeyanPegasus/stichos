package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestExchangeRatesFXInvoicesAndGainLoss(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "fx@sewio.test", "SuperSecret123", "FX Owner", "FX Works")
	token := reg.Data.SessionToken
	today := time.Now().Format("2006-01-02")

	resp, body := env.do(t, http.MethodPost, "/api/v1/exchange-rates", token, map[string]any{
		"quote_currency": "USD", "rate": "83.5", "effective_date": today,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("rate: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/exchange-rates", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "USD") ||
		!strings.Contains(string(body), "83.500000") {
		t.Fatalf("rates: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Export Buyer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerOut.Data.ID, "invoice_date": today, "due_date": today,
		"currency": "USD", "fx_rate": "83",
		"lines": []map[string]any{{"description": "Export fabric", "quantity": "100", "unit": "m",
			"unit_rate": "10", "tax_rate": "18"}},
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"base_amount":"97940.0000"`) ||
		!strings.Contains(string(body), `"fx_rate":"83.000000"`) {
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
	resp, body = env.do(t, http.MethodPost, "/api/v1/customer-receipts", token, map[string]any{
		"customer_id": customerOut.Data.ID, "receipt_date": today, "amount": "500", "method": "bank_transfer",
		"reference": "FX-RCPT-1", "fx_rate": "84",
		"allocations": []map[string]string{{"invoice_id": invoiceOut.Data.ID, "amount": "500"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("receipt: %d %s", resp.StatusCode, body)
	}
	var baseAmount string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT base_amount::text FROM customer_receipts WHERE tenant_id=$1 AND reference='FX-RCPT-1'`,
		reg.Data.ActiveTenant.ID).Scan(&baseAmount); err != nil {
		t.Fatalf("receipt base: %v", err)
	}
	if baseAmount != "42000.0000" {
		t.Fatalf("receipt base = %s", baseAmount)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/fx-gain-loss?from="+today+"&to="+today, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"currency":"USD"`) ||
		!strings.Contains(string(body), `"realized_gain":"500.00"`) ||
		!strings.Contains(string(body), `"base_value":"42000.00"`) {
		t.Fatalf("fx report: %d %s", resp.StatusCode, body)
	}
}
