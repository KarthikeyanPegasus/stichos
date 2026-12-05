package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/auth"
)

func TestBuyerChangeRequestsAndReorder(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "buyerreq@sewio.test", "SuperSecret123", "Request Owner", "Request Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Portal Requester", "customer_type": "business", "email": "buyer@request.test",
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
		"promised_delivery_date": time.Now().AddDate(0, 0, 4).Format("2006-01-02"),
		"lines": []map[string]string{{"description": "Cotton fabric", "quantity": "10",
			"unit": "m", "unit_rate": "100.00", "tax_rate": "5"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("order: %d %s", resp.StatusCode, body)
	}
	var orderOut struct {
		Data salesOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &orderOut)
	orderID := orderOut.Data.ID

	hash, _ := auth.HashPassword("SuperSecret123")
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO customer_accounts (tenant_id, customer_id, email, password_hash, display_name)
		VALUES ($1,$2,'buyer@request.test',$3,'Portal Requester')`, tenantID, customerID, hash); err != nil {
		t.Fatalf("account: %v", err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/portal/login", "", map[string]any{
		"email": "buyer@request.test", "password": "SuperSecret123",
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

	resp, body = env.do(t, http.MethodPost, "/api/v1/public/portal/orders/"+orderID+"/change-requests", portalToken,
		map[string]any{"request_type": "change_date", "details": "Please move delivery by two days."})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("change request: %d %s", resp.StatusCode, body)
	}
	var reqOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &reqOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/orders/"+orderID+"/change-requests", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "move delivery") ||
		!strings.Contains(string(body), `"status":"pending"`) {
		t.Fatalf("staff list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/orders/"+orderID+"/change-requests/"+reqOut.Data.ID, token,
		map[string]any{"status": "rejected", "response": "Production is already scheduled."})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"rejected"`) {
		t.Fatalf("reject: %d %s", resp.StatusCode, body)
	}

	// Approving a cancellation request cancels the order.
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/portal/orders/"+orderID+"/change-requests", portalToken,
		map[string]any{"request_type": "cancel", "details": "We no longer need this order."})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("cancel request: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &reqOut)
	resp, body = env.do(t, http.MethodPatch, "/api/v1/orders/"+orderID+"/change-requests/"+reqOut.Data.ID, token,
		map[string]any{"status": "approved", "response": "Cancelled as requested."})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve cancel: %d %s", resp.StatusCode, body)
	}
	var orderStatus string
	if err := env.pool.QueryRow(ctx, `SELECT status FROM sales_orders WHERE tenant_id=$1 AND id=$2`,
		tenantID, orderID).Scan(&orderStatus); err != nil || orderStatus != "cancelled" {
		t.Fatalf("order status = %s (%v), want cancelled", orderStatus, err)
	}

	// Reorder the cancelled order into a fresh confirmed order.
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/portal/orders/"+orderID+"/reorder", portalToken, map[string]any{})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), "SO-") {
		t.Fatalf("reorder: %d %s", resp.StatusCode, body)
	}
	var reorderOut struct {
		Data struct {
			ID          string `json:"id"`
			OrderNumber string `json:"order_number"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &reorderOut)
	var lines, buyerNotes, auditRows int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM sales_order_lines WHERE tenant_id=$1 AND order_id=$2`,
		tenantID, reorderOut.Data.ID).Scan(&lines); err != nil {
		t.Fatalf("reorder lines: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM buyer_notifications WHERE tenant_id=$1 AND customer_id=$2
		AND event_key='order.change_decided'`, tenantID, customerID).Scan(&buyerNotes); err != nil {
		t.Fatalf("buyer notifications: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs WHERE tenant_id=$1
		AND action IN ('buyer.order_change_requested','order.change_request_decided','buyer.order_reordered')`,
		tenantID).Scan(&auditRows); err != nil {
		t.Fatalf("audit: %v", err)
	}
	if lines != 1 || buyerNotes < 2 || auditRows < 4 {
		t.Fatalf("lines=%d buyerNotes=%d audit=%d", lines, buyerNotes, auditRows)
	}
}
