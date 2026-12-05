package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCourierBookingTrackingAndWebhook(t *testing.T) {
	var mu sync.Mutex
	booked := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/external/orders/create/adhoc":
			booked++
			_, _ = w.Write([]byte(`{"shipment_id":123,"awb_code":"AWB123","courier_name":"Shiprocket Express"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/external/courier/track/awb/AWB123":
			_, _ = w.Write([]byte(`{"tracking_data":{"shipment_track_activities":[{"activity":"Out for delivery","location":"Pune","date":"2026-12-02 10:00:00"}],"shipment_track":[{"current_status":"OUT FOR DELIVERY","activity":"Out for delivery","location":"Pune","date":"2026-12-02 10:00:00"}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "courier@sewio.test", "SuperSecret123", "Courier Owner", "Courier Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPut, "/api/v1/settings/integrations/logistics/shiprocket", token, map[string]any{
		"enabled": true, "config": map[string]string{
			"token": "sr-token", "pickup_location": "Main", "base_url": server.URL,
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save integration: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Courier Buyer", "phone": "9876543210"})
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
		"lines": []map[string]string{{"description": "Cotton fabric", "quantity": "10",
			"unit": "m", "unit_rate": "100", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("order: %d %s", resp.StatusCode, body)
	}
	var orderOut struct {
		Data salesOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &orderOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries", token, map[string]any{
		"order_id": orderOut.Data.ID, "delivery_date": today,
		"lines": []map[string]string{{"order_line_id": orderOut.Data.Lines[0].ID, "quantity": "10"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("delivery: %d %s", resp.StatusCode, body)
	}
	var deliveryOut struct {
		Data delivery `json:"data"`
	}
	_ = json.Unmarshal(body, &deliveryOut)
	deliveryID := deliveryOut.Data.ID

	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries/"+deliveryID+"/courier/book", token, map[string]any{})
	if resp.StatusCode != http.StatusCreated || booked != 1 || !strings.Contains(string(body), "AWB123") {
		t.Fatalf("book: %d %s booked=%d", resp.StatusCode, body, booked)
	}
	var carrier, tracking, provider, status string
	if err := env.pool.QueryRow(ctx, `
		SELECT COALESCE(carrier,''), COALESCE(tracking_number,''), COALESCE(courier_provider,''), status
		FROM deliveries WHERE tenant_id=$1 AND id=$2`, tenantID, deliveryID).
		Scan(&carrier, &tracking, &provider, &status); err != nil {
		t.Fatal(err)
	}
	if carrier != "Shiprocket Express" || tracking != "AWB123" || provider != "shiprocket" || status != "dispatched" {
		t.Fatalf("delivery carrier=%q tracking=%q provider=%q status=%q", carrier, tracking, provider, status)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries/"+deliveryID+"/courier/track", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"added":1`) {
		t.Fatalf("track: %d %s", resp.StatusCode, body)
	}
	var outForDelivery int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM delivery_events WHERE tenant_id=$1 AND delivery_id=$2 AND status='out_for_delivery'`,
		tenantID, deliveryID).Scan(&outForDelivery); err != nil {
		t.Fatal(err)
	}
	if outForDelivery != 1 {
		t.Fatalf("out_for_delivery events = %d", outForDelivery)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/courier-webhook", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("webhook token: %d %s", resp.StatusCode, body)
	}
	var hookOut struct {
		Data struct {
			Token string `json:"token"`
			Path  string `json:"path"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &hookOut)
	if hookOut.Data.Token == "" {
		t.Fatalf("empty token: %s", body)
	}
	hookPayload := map[string]any{
		"event_id": "evt-1", "provider": "shiprocket", "tracking_number": "AWB123",
		"status": "DELIVERED", "location": "Mumbai", "note": "Delivered to receiver",
		"occurred_at": "2026-12-02T12:00:00Z",
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/webhooks/courier/"+hookOut.Data.Token, "", hookPayload)
	if resp.StatusCode != http.StatusAccepted || !strings.Contains(string(body), `"events_added":1`) {
		t.Fatalf("webhook: %d %s", resp.StatusCode, body)
	}
	var delivered, webhookRows, auditRows int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM delivery_events WHERE tenant_id=$1 AND delivery_id=$2 AND status='delivered'`, tenantID, deliveryID).Scan(&delivered); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM courier_webhook_events WHERE tenant_id=$1`, tenantID).Scan(&webhookRows); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='delivery.courier_webhook'`, tenantID).Scan(&auditRows); err != nil {
		t.Fatal(err)
	}
	if delivered != 1 || webhookRows != 1 || auditRows != 1 {
		t.Fatalf("delivered=%d webhook=%d audit=%d", delivered, webhookRows, auditRows)
	}
	if err := env.pool.QueryRow(ctx, `SELECT status FROM deliveries WHERE tenant_id=$1 AND id=$2`, tenantID, deliveryID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "delivered" {
		t.Fatalf("delivery status = %s", status)
	}
	// Retries are idempotent.
	resp, body = env.do(t, http.MethodPost, "/api/v1/webhooks/courier/"+hookOut.Data.Token, "", hookPayload)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "duplicate") {
		t.Fatalf("duplicate webhook: %d %s", resp.StatusCode, body)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM delivery_events WHERE tenant_id=$1 AND delivery_id=$2 AND status='delivered'`, tenantID, deliveryID).Scan(&delivered); err != nil {
		t.Fatal(err)
	}
	if delivered != 1 {
		t.Fatalf("duplicate inserted events: %d", delivered)
	}
	resp, _ = env.do(t, http.MethodPost, "/api/v1/webhooks/courier/bad-token", "", hookPayload)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("bad webhook token = %d", resp.StatusCode)
	}
}
