package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDeliveryRoutePlanningAndCapacity(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "route@sewio.test", "SuperSecret123", "Route Owner", "Route Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var customerID string
	if err := env.pool.QueryRow(ctx, `INSERT INTO customers (tenant_id, code, name) VALUES ($1,'CUS-RT','Route Buyer') RETURNING id`,
		tenantID).Scan(&customerID); err != nil {
		t.Fatal(err)
	}
	today := time.Now().Format("2006-01-02")
	deliveryIDs := []string{}
	for index, weight := range []int{40, 30, 50, 120} {
		var orderID, deliveryID string
		if err := env.pool.QueryRow(ctx, `
			INSERT INTO sales_orders (tenant_id, order_number, customer_id, received_date, promised_delivery_date,
			  status, subtotal, grand_total) VALUES ($1,$2,$3,$4,$4,'ready_to_dispatch',100,100) RETURNING id`,
			tenantID, "SO-RT-"+string(rune('1'+index)), customerID, today).Scan(&orderID); err != nil {
			t.Fatal(err)
		}
		if err := env.pool.QueryRow(ctx, `
			INSERT INTO deliveries (tenant_id, delivery_number, order_id, delivery_date, status, gross_weight)
			VALUES ($1,$2,$3,$4,'planned',$5) RETURNING id`,
			tenantID, "DEL-RT-"+string(rune('1'+index)), orderID, today, weight).Scan(&deliveryID); err != nil {
			t.Fatal(err)
		}
		deliveryIDs = append(deliveryIDs, deliveryID)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/vehicles", token, map[string]any{
		"code": "VAN-1", "name": "Delivery van 1", "capacity_kg": "100", "driver_name": "Ravi",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("vehicle: %d %s", resp.StatusCode, body)
	}
	var vehicleOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &vehicleOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/delivery-runs", token, map[string]any{
		"run_date": today, "vehicle_id": vehicleOut.Data.ID,
		"stops": []map[string]string{
			{"delivery_id": deliveryIDs[0], "eta": "10:30"},
			{"delivery_id": deliveryIDs[1], "eta": "11:15"},
		},
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"total_weight":"70.00"`) {
		t.Fatalf("route: %d %s", resp.StatusCode, body)
	}
	var runOut struct {
		Data struct {
			ID        string `json:"id"`
			RunNumber string `json:"run_number"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &runOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/delivery-runs/"+runOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"sequence":1`) ||
		!strings.Contains(string(body), "Route Buyer") || !strings.Contains(string(body), `"status":"planned"`) {
		t.Fatalf("route detail: %d %s", resp.StatusCode, body)
	}
	// A delivery already on an active route cannot be added again.
	resp, body = env.do(t, http.MethodPost, "/api/v1/delivery-runs", token, map[string]any{
		"run_date": today, "vehicle_id": vehicleOut.Data.ID,
		"stops": []map[string]string{{"delivery_id": deliveryIDs[0]}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "ALREADY_ROUTED") {
		t.Fatalf("duplicate routing: %d %s", resp.StatusCode, body)
	}
	// A 120 kg delivery cannot fit the 100 kg vehicle.
	resp, body = env.do(t, http.MethodPost, "/api/v1/delivery-runs", token, map[string]any{
		"run_date": today, "vehicle_id": vehicleOut.Data.ID,
		"stops": []map[string]string{{"delivery_id": deliveryIDs[3]}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "CAPACITY_EXCEEDED") {
		t.Fatalf("capacity check: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/delivery-runs/"+runOut.Data.ID+"/dispatch", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "dispatched") {
		t.Fatalf("dispatch route: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/delivery-runs?date="+today, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"dispatched"`) {
		t.Fatalf("routes: %d %s", resp.StatusCode, body)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='delivery.run_created'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("audits = %d", audits)
	}
}
