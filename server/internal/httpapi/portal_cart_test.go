package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sewio/sewio/internal/auth"
)

func TestPortalSavedCartsAndDraftOrders(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "carts@sewio.test", "SuperSecret123", "Cart Owner", "Cart Works")
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var customerID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO customers (tenant_id, code, name, email, status)
		VALUES ($1,'CUS-CART','Cart Buyer','cart@buyer.test','active') RETURNING id`, tenantID).Scan(&customerID); err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword("SuperSecret123")
	if err != nil {
		t.Fatal(err)
	}
	var accountID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO customer_accounts (tenant_id, customer_id, email, password_hash, display_name)
		VALUES ($1,$2,'cart@buyer.test',$3,'Cart Buyer') RETURNING id`, tenantID, customerID, hash).Scan(&accountID); err != nil {
		t.Fatal(err)
	}
	var orderID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO sales_orders (tenant_id, order_number, customer_id, received_date, promised_delivery_date,
		  status, priority, currency, subtotal, tax_total, grand_total)
		VALUES ($1,'ORD-CART-1',$2,CURRENT_DATE,CURRENT_DATE+7,'confirmed','normal','INR',1000,180,1180)
		RETURNING id`, tenantID, customerID).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO sales_order_lines
			(tenant_id, order_id, description, quantity, unit, unit_rate, tax_rate,
			 line_subtotal, tax_amount, line_total, sort_order)
		VALUES ($1,$2,'Cart Jersey',10,'pcs',100,18,1000,180,1180,0)`, tenantID, orderID); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/public/portal/login", "", map[string]any{
		"email": "cart@buyer.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("portal login: %d %s", resp.StatusCode, body)
	}
	token := ""
	for _, cookie := range resp.Cookies() {
		if cookie.Name == portalSessionCookie {
			token = cookie.Value
		}
	}
	if token == "" {
		t.Fatal("portal login did not set a session cookie")
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/public/portal/orders/"+orderID+"/carts", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"line_count":1`) {
		t.Fatalf("save order as cart: %d %s", resp.StatusCode, body)
	}
	var cartOut struct {
		Data portalCart `json:"data"`
	}
	if err := json.Unmarshal(body, &cartOut); err != nil {
		t.Fatal(err)
	}
	cartID := cartOut.Data.ID
	if cartOut.Data.Name != "Reorder ORD-CART-1" || cartOut.Data.Subtotal != "1000.0000" {
		t.Fatalf("cart = %+v", cartOut.Data)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/portal/carts", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), cartID) {
		t.Fatalf("list carts: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/public/portal/carts/"+cartID, token, map[string]any{
		"name": "Autumn repeat", "notes": "Please confirm lead time",
		"lines": []map[string]any{{"description": "Cart Jersey", "quantity": "12", "unit": "pcs",
			"unit_price": "100", "tax_rate": "18"}},
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"name":"Autumn repeat"`) ||
		!strings.Contains(string(body), `"subtotal":"1200.0000"`) {
		t.Fatalf("update cart: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/portal/carts/"+cartID+"/order", token, map[string]any{})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"status":"draft"`) {
		t.Fatalf("convert cart: %d %s", resp.StatusCode, body)
	}
	var converted struct {
		Data struct {
			ID          string `json:"id"`
			OrderNumber string `json:"order_number"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &converted); err != nil {
		t.Fatal(err)
	}
	var status, subtotal, taxTotal, grandTotal string
	if err := env.pool.QueryRow(ctx, `
		SELECT status, subtotal::text, tax_total::text, grand_total::text
		FROM sales_orders WHERE tenant_id=$1 AND id=$2`, tenantID, converted.Data.ID).
		Scan(&status, &subtotal, &taxTotal, &grandTotal); err != nil {
		t.Fatal(err)
	}
	if status != "draft" || subtotal != "1200.0000" || taxTotal != "216.0000" || grandTotal != "1416.0000" {
		t.Fatalf("draft order status=%s subtotal=%s tax=%s total=%s", status, subtotal, taxTotal, grandTotal)
	}
	var cartStatus string
	if err := env.pool.QueryRow(ctx, `SELECT status FROM customer_carts WHERE id=$1`, cartID).Scan(&cartStatus); err != nil {
		t.Fatal(err)
	}
	if cartStatus != "ordered" {
		t.Fatalf("cart status = %s", cartStatus)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/portal/carts", token, map[string]any{
		"account_id": accountID, "name": "Manual cart",
		"lines": []map[string]any{{"description": "Sample line", "quantity": "2", "unit_price": "50"}},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("manual cart: %d %s", resp.StatusCode, body)
	}
	var manual struct {
		Data portalCart `json:"data"`
	}
	if err := json.Unmarshal(body, &manual); err != nil {
		t.Fatal(err)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/public/portal/carts/"+manual.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete cart = %d", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/public/portal/carts", "", nil)
	if resp.StatusCode == http.StatusOK {
		t.Fatal("unauthenticated cart list succeeded")
	}
}
