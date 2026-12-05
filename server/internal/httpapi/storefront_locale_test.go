package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestStorefrontLanguagesAndCurrencies(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "localeshop@sewio.test", "SuperSecret123", "Locale Shop", "Locale Store")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()
	var slug string
	if err := env.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id=$1`, tenantID).Scan(&slug); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/settings/storefront", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("settings: %d %s", resp.StatusCode, body)
	}
	var current struct {
		Data struct {
			Settings map[string]any `json:"settings"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &current)
	settings := current.Data.Settings
	settings["enabled"] = true
	settings["default_language"] = "en"
	settings["languages"] = []string{"en", "hi", "ta", "gu"}
	settings["currencies"] = []map[string]string{{"code": "INR", "rate": "1", "symbol": "₹"}, {"code": "USD", "rate": "0.012", "symbol": "$"}}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/storefront", token, settings)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save settings: %d %s", resp.StatusCode, body)
	}
	var productID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO products (tenant_id, sku, name, product_type, default_sale_rate, default_tax_rate, status)
		VALUES ($1,'SF-LOCALE','Locale product','goods',1000,0,'active') RETURNING id`, tenantID).Scan(&productID); err != nil {
		t.Fatal(err)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug+"?lang=hi&currency=USD", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"language":"hi"`) ||
		!strings.Contains(string(body), `"currency":"USD"`) ||
		!strings.Contains(string(body), `"exchange_rate":"0.012000"`) ||
		!strings.Contains(string(body), `"catalogue":"उत्पाद सूची"`) ||
		!strings.Contains(string(body), `"price":"12.00"`) {
		t.Fatalf("public storefront: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/orders", "", map[string]any{
		"customer": map[string]string{"name": "Locale Buyer", "email": "locale@example.com"},
		"currency": "USD",
		"lines":    []map[string]string{{"product_id": productID, "quantity": "2"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("order: %d %s", resp.StatusCode, body)
	}
	var currency, grand string
	if err := env.pool.QueryRow(ctx, `
		SELECT currency, grand_total::text FROM sales_orders WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 1`, tenantID).
		Scan(&currency, &grand); err != nil {
		t.Fatal(err)
	}
	if currency != "USD" || grand != "24.0000" {
		t.Fatalf("order currency=%s total=%s", currency, grand)
	}
}
