package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/auth"
)

func TestDeliveryTransportAndEWayBillDetails(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "transport@sewio.test", "SuperSecret123", "Transport Owner", "Transport Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var customerID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO customers (tenant_id, code, name, email, status)
		VALUES ($1,'CUS-TRN','Transport Buyer','transport@buyer.test','active') RETURNING id`, tenantID).Scan(&customerID); err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword("SuperSecret123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO customer_accounts (tenant_id, customer_id, email, password_hash, display_name)
		VALUES ($1,$2,'transport@buyer.test',$3,'Transport Buyer')`, tenantID, customerID, hash); err != nil {
		t.Fatal(err)
	}
	var orderID, lineID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO sales_orders (tenant_id, order_number, customer_id, received_date, promised_delivery_date,
		  status, priority, currency, subtotal, tax_total, grand_total)
		VALUES ($1,'ORD-TRN-1',$2,CURRENT_DATE,CURRENT_DATE+7,'confirmed','normal','INR',1000,180,1180)
		RETURNING id`, tenantID, customerID).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO sales_order_lines
			(tenant_id, order_id, description, quantity, unit, unit_rate, tax_rate,
			 line_subtotal, tax_amount, line_total, sort_order)
		VALUES ($1,$2,'Transport Jersey',10,'pcs',100,18,1000,180,1180,0) RETURNING id`,
		tenantID, orderID).Scan(&lineID); err != nil {
		t.Fatal(err)
	}
	deliveryDate := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	resp, body := env.do(t, http.MethodPost, "/api/v1/deliveries", token, map[string]any{
		"order_id": orderID, "delivery_date": deliveryDate, "carrier": "BlueDart",
		"tracking_number": "BD123", "transporter_name": "Speed Logistics",
		"transporter_gstin": "33AABCS1429B1ZX", "transporter_id": "TRN-9",
		"transporter_phone": "9876543210", "vehicle_number": "TN38AB1234",
		"transport_mode": "road", "transport_distance_km": "42",
		"eway_bill_number": "EWB-1001", "eway_bill_date": deliveryDate, "eway_status": "generated",
		"lines": []map[string]any{{"order_line_id": lineID, "quantity": "5"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create delivery: %d %s", resp.StatusCode, body)
	}
	var deliveryOut struct {
		Data delivery `json:"data"`
	}
	if err := json.Unmarshal(body, &deliveryOut); err != nil {
		t.Fatal(err)
	}
	d := deliveryOut.Data
	if d.TransporterName == nil || *d.TransporterName != "Speed Logistics" ||
		d.VehicleNumber == nil || *d.VehicleNumber != "TN38AB1234" ||
		d.EWayBillNumber == nil || *d.EWayBillNumber != "EWB-1001" || d.EWayStatus != "generated" ||
		d.TransportDistance == nil || *d.TransportDistance != 42 {
		t.Fatalf("delivery transport = %+v", d)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/deliveries/"+d.ID+"/transport", token, map[string]any{
		"carrier": "Own vehicle", "transporter_name": "In-house",
		"vehicle_number": "TN38XY9876", "transport_mode": "road",
		"transport_distance_km": "12", "eway_bill_number": "EWB-2002",
		"eway_bill_date": deliveryDate, "eway_status": "generated",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"eway_bill_number":"EWB-2002"`) ||
		!strings.Contains(string(body), `"vehicle_number":"TN38XY9876"`) {
		t.Fatalf("update transport: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/deliveries/"+d.ID+"/transport", token, map[string]any{
		"eway_status": "generated", "eway_bill_number": "",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "REQUIRED") {
		t.Fatalf("missing eway number: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/deliveries/"+d.ID+"/transport", token, map[string]any{
		"transporter_gstin": "INVALID",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "INVALID") {
		t.Fatalf("invalid gstin: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/public/portal/login", "", map[string]any{
		"email": "transport@buyer.test", "password": "SuperSecret123",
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
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/portal/orders/"+orderID+"/shipments", portalToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"transporter_name":"In-house"`) ||
		!strings.Contains(string(body), `"eway_bill_number":"EWB-2002"`) {
		t.Fatalf("portal shipment transport: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/deliveries/"+d.ID+"/packing-list", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "application/pdf") ||
		!strings.HasPrefix(string(body), "%PDF-") {
		t.Fatalf("packing list: %d %s", resp.StatusCode, body)
	}
}
