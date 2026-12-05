package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestSalesBudgetPerformanceAndForecast(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "budget@sewio.test", "SuperSecret123", "Budget Owner", "Budget Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	monthKey := monthStart.Format("2006-01")
	resp, body := env.do(t, http.MethodPost, "/api/v1/sales-budgets", token, map[string]any{
		"month": monthKey, "amount": "1000", "notes": "Board budget",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("budget: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/sales-budgets", token, nil)
	if resp.StatusCode != http.StatusOK || !stringsContains(body, monthKey) || !stringsContains(body, "Board budget") {
		t.Fatalf("budgets: %d %s", resp.StatusCode, body)
	}
	var customerID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO customers (tenant_id, code, name) VALUES ($1,'CUS-BUDGET','Budget Buyer') RETURNING id::text`,
		tenantID).Scan(&customerID); err != nil {
		t.Fatalf("customer: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO sales_orders
			(tenant_id, order_number, customer_id, received_date, promised_delivery_date, status, grand_total)
		VALUES ($1,'SO-BUDGET-1',$2,$3,$3,'confirmed',500)`,
		tenantID, customerID, now.Format("2006-01-02")); err != nil {
		t.Fatalf("order: %v", err)
	}

	resp, body = env.do(t, http.MethodGet,
		"/api/v1/reports/sales-performance?from="+monthStart.Format("2006-01-02")+"&to="+now.Format("2006-01-02"), token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("performance: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data struct {
			Rows []struct {
				Month    string `json:"Month"`
				Actual   string `json:"Actual"`
				Budget   string `json:"Budget"`
				Variance string `json:"Variance"`
				Forecast string `json:"Forecast"`
			} `json:"rows"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &out)
	if len(out.Data.Rows) != 1 {
		t.Fatalf("rows = %d: %s", len(out.Data.Rows), body)
	}
	row := out.Data.Rows[0]
	if row.Month != monthKey || row.Actual != "500.00" || row.Budget != "1000.00" ||
		row.Variance != "-500.00" || row.Forecast == "0.00" {
		t.Fatalf("performance row: %+v", row)
	}
}

func stringsContains(body []byte, needle string) bool {
	return len(body) > 0 && len(needle) > 0 && stringContains(string(body), needle)
}

func stringContains(haystack, needle string) bool {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
