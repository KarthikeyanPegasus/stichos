package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestInboundChannelCreatesAndUpdatesOrders(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "inbound@sewio.test", "SuperSecret123", "Inbound Owner", "Inbound Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/inbound-channels", token, map[string]any{
		"name": "Email orders", "channel": "email",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create channel: %d %s", resp.StatusCode, body)
	}
	var created struct {
		Data struct {
			ID    string `json:"id"`
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &created)
	if created.Data.Token == "" || created.Data.ID == "" {
		t.Fatalf("channel: %s", body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/inbound-channels", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Email orders") {
		t.Fatalf("list channels: %d %s", resp.StatusCode, body)
	}

	inbound := "/api/v1/inbound/orders/" + created.Data.Token
	resp, body = env.do(t, http.MethodPost, inbound, "", map[string]any{
		"from":    "buyer@example.com",
		"subject": "10 metres of premium fabric",
		"body":    "Please confirm delivery next week.",
		"lines": []map[string]string{{
			"description": "Premium fabric", "quantity": "10", "unit": "m",
			"unit_rate": "100", "tax_rate": "5",
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("inbound order: %d %s", resp.StatusCode, body)
	}
	var orderOut struct {
		Data struct {
			OrderID     string `json:"order_id"`
			OrderNumber string `json:"order_number"`
			Updated     bool   `json:"updated"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &orderOut)
	if orderOut.Data.Updated || orderOut.Data.OrderNumber == "" {
		t.Fatalf("created order: %s", body)
	}
	var orders, customers, comms int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM sales_orders WHERE tenant_id=$1`, tenantID).Scan(&orders); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM customers WHERE tenant_id=$1`, tenantID).Scan(&customers); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM customer_communications WHERE tenant_id=$1 AND direction='inbound'`, tenantID).Scan(&comms); err != nil {
		t.Fatal(err)
	}
	if orders != 1 || customers != 1 || comms != 1 {
		t.Fatalf("orders=%d customers=%d comms=%d", orders, customers, comms)
	}
	var grand string
	if err := env.pool.QueryRow(ctx, `SELECT grand_total::text FROM sales_orders WHERE tenant_id=$1`, tenantID).Scan(&grand); err != nil {
		t.Fatal(err)
	}
	if grand != "1050.0000" {
		t.Fatalf("grand total = %s", grand)
	}

	// Same order number updates notes rather than creating a second order.
	resp, body = env.do(t, http.MethodPost, inbound, "", map[string]any{
		"order_number": orderOut.Data.OrderNumber,
		"body":         "Buyer confirmed the delivery date.",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("update inbound: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &orderOut)
	if !orderOut.Data.Updated {
		t.Fatalf("expected update: %s", body)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM sales_orders WHERE tenant_id=$1`, tenantID).Scan(&orders); err != nil {
		t.Fatal(err)
	}
	if orders != 1 {
		t.Fatalf("orders after update = %d", orders)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/inbound/orders/not-a-real-token", "", map[string]any{
		"body": "hello",
	})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("bad token: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPatch, "/api/v1/inbound-channels/"+created.Data.ID, token,
		map[string]any{"enabled": false})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable channel: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodPost, inbound, "", map[string]any{"body": "after disable"})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("disabled channel = %d", resp.StatusCode)
	}
}
