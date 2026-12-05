package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestProfitabilityDrilldownByCustomerProductAndOrder(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "profit@sewio.test", "SuperSecret123", "Profit Owner", "Profit Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Profit Buyer"})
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
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
		"customer_id": customerOut.Data.ID, "received_date": today,
		"promised_delivery_date": time.Now().AddDate(0, 0, 3).Format("2006-01-02"),
		"lines": []map[string]string{{"description": "Premium fabric", "quantity": "10",
			"unit": "m", "unit_rate": "100", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("order: %d %s", resp.StatusCode, body)
	}
	var orderOut struct {
		Data salesOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &orderOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerOut.Data.ID, "order_id": orderOut.Data.ID,
		"invoice_date": today, "due_date": today,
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
		INSERT INTO expenses (tenant_id, expense_number, expense_date, category, description, amount, status)
		VALUES ($1,'EXP-PROFIT-1',$2,'materials','Fabric cost',300,'approved')`, tenantID, today); err != nil {
		t.Fatalf("expense: %v", err)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/profitability?from="+today+"&to="+today, token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("profitability: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data struct {
			Revenue   string           `json:"revenue"`
			Expenses  string           `json:"expenses"`
			CostRatio string           `json:"cost_ratio_percent"`
			Customers []map[string]any `json:"customers"`
			Products  []map[string]any `json:"products"`
			Orders    []map[string]any `json:"orders"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &out)
	if out.Data.Revenue != "1000.0000" || out.Data.Expenses != "300.0000" || out.Data.CostRatio != "30.00" {
		t.Fatalf("totals: %+v", out.Data)
	}
	if len(out.Data.Customers) != 1 || out.Data.Customers[0]["margin"] != "700.00" {
		t.Fatalf("customers: %+v", out.Data.Customers)
	}
	if len(out.Data.Products) != 1 || out.Data.Products[0]["margin"] != "700.00" ||
		out.Data.Products[0]["name"] != "Premium fabric" {
		t.Fatalf("products: %+v", out.Data.Products)
	}
	if len(out.Data.Orders) != 1 || out.Data.Orders[0]["margin"] != "700.00" {
		t.Fatalf("orders: %+v", out.Data.Orders)
	}
}
