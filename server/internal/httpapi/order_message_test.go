package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/auth"
)

func TestOrderMessagingBetweenBuyerAndSupplier(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "messages@sewio.test", "SuperSecret123", "Message Owner", "Message Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Messaging Buyer", "customer_type": "business", "email": "buyer@message.test",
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
		"promised_delivery_date": time.Now().AddDate(0, 0, 5).Format("2006-01-02"),
		"lines": []map[string]string{{"description": "Cotton fabric", "quantity": "20",
			"unit": "m", "unit_rate": "100.00", "tax_rate": "5"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("order: %d %s", resp.StatusCode, body)
	}
	var orderOut struct {
		Data salesOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &orderOut)

	hash, err := auth.HashPassword("SuperSecret123")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO customer_accounts (tenant_id, customer_id, email, password_hash, display_name)
		VALUES ($1,$2,'buyer@message.test',$3,'Messaging Buyer')`, tenantID, customerID, hash); err != nil {
		t.Fatalf("portal account: %v", err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/portal/login", "", map[string]any{
		"email": "buyer@message.test", "password": "SuperSecret123",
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
	if portalToken == "" {
		t.Fatal("portal token missing")
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/public/portal/orders/"+orderOut.Data.ID+"/messages", portalToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("buyer list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/portal/orders/"+orderOut.Data.ID+"/messages", portalToken,
		map[string]any{"body": "Can you confirm the shade before dispatch?"})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"author_role":"buyer"`) {
		t.Fatalf("buyer message: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/orders/"+orderOut.Data.ID+"/messages", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "confirm the shade") {
		t.Fatalf("supplier list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders/"+orderOut.Data.ID+"/messages", token,
		map[string]any{"body": "Shade approved. We will dispatch tomorrow."})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"author_role":"supplier"`) {
		t.Fatalf("supplier message: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/portal/orders/"+orderOut.Data.ID+"/messages", portalToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Shade approved") ||
		!strings.Contains(string(body), "confirm the shade") {
		t.Fatalf("buyer thread after reply: %d %s", resp.StatusCode, body)
	}

	var buyerNotifications, auditCount int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM buyer_notifications
		WHERE tenant_id=$1 AND customer_id=$2 AND event_key='order.message_received'`,
		tenantID, customerID).Scan(&buyerNotifications); err != nil {
		t.Fatalf("buyer notifications: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs
		WHERE tenant_id=$1 AND action IN ('buyer.order_message_posted','order.message_posted')`,
		tenantID).Scan(&auditCount); err != nil {
		t.Fatalf("message audit: %v", err)
	}
	if buyerNotifications != 1 || auditCount != 2 {
		t.Fatalf("notifications=%d audit=%d", buyerNotifications, auditCount)
	}
}
