package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestDataQualityReport(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "quality@sewio.test", "SuperSecret123", "Quality Owner", "Quality Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "No GST Buyer", "customer_type": "business",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/suppliers", token, map[string]any{
		"name": "No GST Supplier",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("supplier: %d %s", resp.StatusCode, body)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO products (tenant_id, sku, name) VALUES ($1,'SKU-DQ','Unpriced product')`,
		tenantID); err != nil {
		t.Fatalf("product: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO materials (tenant_id, code, name) VALUES ($1,'MAT-DQ','Uncosted material')`,
		tenantID); err != nil {
		t.Fatalf("material: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO production_routes (tenant_id, code, name) VALUES ($1,'RT-DQ','Empty route')`,
		tenantID); err != nil {
		t.Fatalf("route: %v", err)
	}
	var customerID string
	if err := env.pool.QueryRow(ctx, `
		SELECT id::text FROM customers WHERE tenant_id=$1 LIMIT 1`, tenantID).Scan(&customerID); err != nil {
		t.Fatalf("customer id: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO sales_orders
			(tenant_id, order_number, customer_id, received_date, promised_delivery_date, status)
		VALUES ($1,'SO-DQ-1',$2,$3,$3,'confirmed')`,
		tenantID, customerID, time.Now().Format("2006-01-02")); err != nil {
		t.Fatalf("order: %v", err)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/data-quality", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("data quality: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data struct {
			TotalIssues int                `json:"total_issues"`
			Checks      []dataQualityCheck `json:"checks"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &out)
	byKey := map[string]dataQualityCheck{}
	for _, check := range out.Data.Checks {
		byKey[check.Key] = check
	}
	expect := map[string]int{
		"customers_no_gstin": 1, "suppliers_no_gstin": 1, "products_no_unit": 1,
		"products_no_price": 1, "materials_no_unit": 1, "materials_zero_cost": 1,
		"routes_no_stages": 1, "orders_no_address": 1,
	}
	for key, want := range expect {
		check, ok := byKey[key]
		if !ok || check.Count != want {
			t.Fatalf("%s count = %d (found=%v), want %d", key, check.Count, ok, want)
		}
	}
	if len(byKey["products_no_unit"].Sample) != 1 || out.Data.TotalIssues < 8 {
		t.Fatalf("sample/total issues: %+v total=%d", byKey["products_no_unit"].Sample, out.Data.TotalIssues)
	}
}
