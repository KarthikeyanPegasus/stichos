package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/auth"
)

func TestShipmentTrackingPODPackingListAndPortal(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "ship@sewio.test", "SuperSecret123", "Ship Owner", "Ship Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Shipping Buyer", "customer_type": "business", "email": "buyer@ship.test",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)
	customerID := customerOut.Data.ID

	today := time.Now().Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
		"customer_id": customerID, "received_date": today,
		"promised_delivery_date": time.Now().AddDate(0, 0, 3).Format("2006-01-02"),
		"lines": []map[string]string{{"description": "Cotton fabric", "quantity": "50",
			"unit": "m", "unit_rate": "100.00", "tax_rate": "5"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("order: %d %s", resp.StatusCode, body)
	}
	var orderOut struct {
		Data salesOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &orderOut)
	order := orderOut.Data

	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries", token, map[string]any{
		"order_id": order.ID, "delivery_date": today, "carrier": "BlueDart",
		"tracking_number": "BD123456",
		"lines":           []map[string]string{{"order_line_id": order.Lines[0].ID, "quantity": "50"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("delivery: %d %s", resp.StatusCode, body)
	}
	var deliveryOut struct {
		Data delivery `json:"data"`
	}
	_ = json.Unmarshal(body, &deliveryOut)
	deliveryID := deliveryOut.Data.ID

	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries/"+deliveryID+"/dispatch", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dispatch: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/deliveries/"+deliveryID+"/tracking", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"in_transit"`) {
		t.Fatalf("tracking after dispatch: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries/"+deliveryID+"/tracking", token, map[string]any{
		"status": "out_for_delivery", "location": "Tiruppur hub", "note": "On the delivery vehicle",
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), "out_for_delivery") {
		t.Fatalf("tracking event: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/deliveries/"+deliveryID+"/packing-list", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("packing list: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries/"+deliveryID+"/pod", token, map[string]any{
		"received_by_name": "Ravi Kumar", "received_at": today, "notes": "Cartons intact",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"delivered"`) {
		t.Fatalf("POD: %d %s", resp.StatusCode, body)
	}
	var deliveredAt *time.Time
	var podName *string
	if err := env.pool.QueryRow(ctx, `
		SELECT delivered_at, pod_received_by_name FROM deliveries WHERE tenant_id=$1 AND id=$2`,
		tenantID, deliveryID).Scan(&deliveredAt, &podName); err != nil {
		t.Fatalf("delivery POD row: %v", err)
	}
	if deliveredAt == nil || podName == nil || *podName != "Ravi Kumar" {
		t.Fatalf("POD not stored: deliveredAt=%v pod=%v", deliveredAt, podName)
	}
	var orderStatus string
	if err := env.pool.QueryRow(ctx, `SELECT status FROM sales_orders WHERE tenant_id=$1 AND id=$2`,
		tenantID, order.ID).Scan(&orderStatus); err != nil {
		t.Fatalf("order status: %v", err)
	}
	if orderStatus != "delivered" {
		t.Fatalf("order status = %s, want delivered", orderStatus)
	}

	// Buyer portal sees the shipment and its tracking timeline.
	hash, err := auth.HashPassword("SuperSecret123")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO customer_accounts (tenant_id, customer_id, email, password_hash, display_name)
		VALUES ($1,$2,'buyer@ship.test',$3,'Shipping Buyer')`, tenantID, customerID, hash); err != nil {
		t.Fatalf("portal account: %v", err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/portal/login", "", map[string]any{
		"email": "buyer@ship.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("portal login: %d %s", resp.StatusCode, body)
	}
	portalToken := ""
	for _, cookie := range resp.Cookies() {
		if cookie.Name == portalSessionCookie {
			portalToken = cookie.Value
		}
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/portal/orders/"+order.ID+"/shipments", portalToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "BD123456") ||
		!strings.Contains(string(body), "out_for_delivery") || !strings.Contains(string(body), "Ravi Kumar") {
		t.Fatalf("portal shipments: %d %s", resp.StatusCode, body)
	}
	var auditCount, eventCount int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action IN ('delivery.tracking_updated','delivery.pod_recorded')`,
		tenantID).Scan(&auditCount); err != nil {
		t.Fatalf("audit: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM delivery_events WHERE tenant_id=$1 AND delivery_id=$2`,
		tenantID, deliveryID).Scan(&eventCount); err != nil {
		t.Fatalf("events: %v", err)
	}
	if auditCount < 2 || eventCount < 3 {
		t.Fatalf("audit=%d events=%d", auditCount, eventCount)
	}
}
