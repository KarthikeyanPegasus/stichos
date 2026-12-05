package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCommerceShopifyAndWooCommerceImport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/admin/api/2024-10/orders.json":
			if r.Header.Get("X-Shopify-Access-Token") != "shop-token" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"orders":[{"id":9001,"name":"#1001","created_at":"2026-11-30T09:00:00Z","email":"shop.buyer@example.com","currency":"INR","subtotal_price":"200.00","total_tax":"20.00","total_price":"220.00","customer":{"first_name":"Shop","last_name":"Buyer"},"shipping_address":{"name":"Shop Buyer","address1":"12 Market Road","city":"Pune","province":"MH","zip":"411001","country":"India","phone":"9876500001"},"line_items":[{"title":"Linen shirt","sku":"LS-1","quantity":2,"price":"80.00"},{"title":"Cotton scarf","sku":"CS-1","quantity":1,"price":"40.00"}]}]}`))
		case "/wp-json/wc/v3/orders":
			user, pass, ok := r.BasicAuth()
			if !ok || user != "ck_test" || pass != "cs_test" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`[{"id":7001,"number":"7001","date_created_gmt":"2026-11-30T08:00:00","currency":"INR","total":"150.00","subtotal":"150.00","total_tax":"0.00","billing":{"first_name":"Woo","last_name":"Buyer","email":"woo.buyer@example.com","phone":"9876500002","address_1":"9 MG Road","city":"Mumbai","state":"MH","postcode":"400001","country":"IN"},"line_items":[{"name":"Silk stole","sku":"SS-1","quantity":1,"price":150}]}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "commerce@sewio.test", "SuperSecret123", "Commerce Owner", "Commerce Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/settings/integrations/commerce/shopify/import", token, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unconfigured import: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/integrations/commerce/shopify", token, map[string]any{
		"enabled": true, "config": map[string]string{"access_token": "shop-token", "base_url": server.URL},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save shopify: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/integrations/commerce/woocommerce", token, map[string]any{
		"enabled": true, "config": map[string]string{"consumer_key": "ck_test", "consumer_secret": "cs_test", "base_url": server.URL},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save woo: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/integrations/commerce/shopify/import", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("shopify import: %d %s", resp.StatusCode, body)
	}
	var importOut struct {
		Data struct {
			Imported int `json:"imported"`
			Skipped  int `json:"skipped"`
			Failed   int `json:"failed"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &importOut)
	if importOut.Data.Imported != 1 || importOut.Data.Failed != 0 {
		t.Fatalf("shopify import: %+v %s", importOut.Data, body)
	}
	var orderNumber, grand, customerEmail, status string
	var lines int
	if err := env.pool.QueryRow(ctx, `
		SELECT o.order_number, o.grand_total::text, c.email::text, o.status,
		       (SELECT count(*) FROM sales_order_lines l WHERE l.tenant_id=o.tenant_id AND l.order_id=o.id)
		FROM sales_orders o JOIN customers c ON c.tenant_id=o.tenant_id AND c.id=o.customer_id
		WHERE o.tenant_id=$1 AND o.order_number LIKE 'SHOP-%'`, tenantID).
		Scan(&orderNumber, &grand, &customerEmail, &status, &lines); err != nil {
		t.Fatalf("shopify order: %v", err)
	}
	if orderNumber != "SHOP-1001" || grand != "220.0000" || customerEmail != "shop.buyer@example.com" ||
		status != "confirmed" || lines != 2 {
		t.Fatalf("shopify order number=%q grand=%q email=%q status=%q lines=%d",
			orderNumber, grand, customerEmail, status, lines)
	}
	var links int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM commerce_order_links WHERE tenant_id=$1 AND provider='shopify' AND external_order_id='9001'`, tenantID).Scan(&links); err != nil {
		t.Fatal(err)
	}
	if links != 1 {
		t.Fatalf("shopify links = %d", links)
	}

	// Re-import is idempotent.
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/integrations/commerce/shopify/import", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second shopify import: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &importOut)
	if importOut.Data.Imported != 0 || importOut.Data.Skipped != 1 {
		t.Fatalf("second shopify import: %+v", importOut.Data)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/integrations/commerce/woocommerce/import", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("woo import: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &importOut)
	if importOut.Data.Imported != 1 || importOut.Data.Failed != 0 {
		t.Fatalf("woo import: %+v", importOut.Data)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT o.order_number, o.grand_total::text FROM sales_orders o
		WHERE o.tenant_id=$1 AND o.order_number LIKE 'WOO-%'`, tenantID).
		Scan(&orderNumber, &grand); err != nil {
		t.Fatalf("woo order: %v", err)
	}
	if orderNumber != "WOO-7001" || grand != "150.0000" {
		t.Fatalf("woo order number=%q grand=%q", orderNumber, grand)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/integrations/commerce/shopify/runs", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"imported":1`) {
		t.Fatalf("runs: %d %s", resp.StatusCode, body)
	}
}
