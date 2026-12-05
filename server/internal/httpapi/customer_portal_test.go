package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestCustomerPortalRegisterLoginAndOrders(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "portal@sewio.test", "SuperSecret123", "Portal Owner", "Portal Works")
	token := registered.Data.SessionToken
	tenantID := registered.Data.ActiveTenant.ID

	var slug string
	if err := env.pool.QueryRow(t.Context(), `SELECT slug FROM tenants WHERE id = $1`, tenantID).Scan(&slug); err != nil {
		t.Fatalf("load slug: %v", err)
	}

	resp, body := env.do(t, http.MethodPut, "/api/v1/settings/storefront", token, map[string]any{
		"enabled": true, "ordering_enabled": true, "headline": "Order from Portal Works",
		"accent_color": "#0071e3", "background_color": "#f5f5f7", "surface_color": "#ffffff",
		"text_color": "#1d1d1f", "font_family": "system", "corner_radius": 14,
		"min_order_value": "0", "lead_time_days": 7, "deposit_percent": 10,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save storefront: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/products", token, map[string]any{
		"sku": "PORTAL-1", "name": "Portal Jersey", "default_sale_rate": "100", "default_tax_rate": "0",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create product: %d %s", resp.StatusCode, body)
	}
	var productOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &productOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/register", "", map[string]any{
		"name": "Meena Buyer", "email": "meena@portal.test", "password": "SuperSecret123",
		"phone": "9876543210", "company": "Meena Apparel",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register customer: %d %s", resp.StatusCode, body)
	}
	customerToken := ""
	for _, cookie := range resp.Cookies() {
		if cookie.Name == customerSessionCookie {
			customerToken = cookie.Value
		}
	}
	if customerToken == "" {
		t.Fatalf("register did not set %s", customerSessionCookie)
	}
	var accountOut struct {
		Data struct {
			CustomerID   string `json:"customer_id"`
			CustomerName string `json:"customer_name"`
			Email        string `json:"email"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &accountOut); err != nil {
		t.Fatalf("decode account: %v", err)
	}
	if accountOut.Data.CustomerName != "Meena Apparel" || accountOut.Data.Email != "meena@portal.test" {
		t.Fatalf("unexpected account: %+v", accountOut.Data)
	}

	// Duplicate registration is rejected.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/register", "", map[string]any{
		"name": "Meena Again", "email": "meena@portal.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate register = %d, want 409", resp.StatusCode)
	}

	// Wrong password fails, correct password signs in.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/login", "", map[string]any{
		"email": "meena@portal.test", "password": "WrongPassword1",
	})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password = %d, want 401", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/login", "", map[string]any{
		"email": "meena@portal.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("customer login: %d %s", resp.StatusCode, body)
	}

	// The signed-in buyer places an order and it is linked to their customer record.
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/orders", customerToken, map[string]any{
		"customer": map[string]string{"name": "Meena Buyer", "email": "meena@portal.test"},
		"lines":    []map[string]string{{"product_id": productOut.Data.ID, "quantity": "12"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("signed-in order: %d %s", resp.StatusCode, body)
	}
	var orderOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &orderOut)

	resp, body = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug+"/account/orders", customerToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "ORD-") {
		t.Fatalf("customer orders: %d %s", resp.StatusCode, body)
	}
	var ordersOut struct {
		Data []struct {
			ID          string `json:"id"`
			OrderNumber string `json:"order_number"`
			Status      string `json:"status"`
			GrandTotal  string `json:"grand_total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &ordersOut); err != nil {
		t.Fatalf("decode orders: %v", err)
	}
	if len(ordersOut.Data) != 1 || ordersOut.Data[0].Status != "draft" || ordersOut.Data[0].GrandTotal != "1200.00" {
		t.Fatalf("unexpected customer orders: %+v", ordersOut.Data)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug+"/account/orders/"+orderOut.Data.ID, customerToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Portal Jersey") {
		t.Fatalf("customer order detail: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug+"/account", customerToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"order_count":1`) {
		t.Fatalf("customer account: %d %s", resp.StatusCode, body)
	}

	// Unauthenticated access is rejected.
	resp, _ = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug+"/account/orders", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous orders = %d, want 401", resp.StatusCode)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/logout", customerToken, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logout: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug+"/account", customerToken, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("session after logout = %d, want 401", resp.StatusCode)
	}

	// Re-authenticate after the logout assertion above.
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/login", "", map[string]any{
		"email": "meena@portal.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("re-login: %d %s", resp.StatusCode, body)
	}
	for _, cookie := range resp.Cookies() {
		if cookie.Name == customerSessionCookie {
			customerToken = cookie.Value
		}
	}

	// The order status trigger queues buyer email as well as in-app notifications.
	var statusEmails int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM buyer_email_outbox
		WHERE tenant_id = $1 AND template_key = 'buyer.order_status'`, tenantID).Scan(&statusEmails); err != nil {
		t.Fatalf("status email outbox: %v", err)
	}
	if statusEmails == 0 {
		t.Fatal("no buyer order-status email queued")
	}

	// Buyer in-app notifications are created by the order status trigger.
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug+"/account/notifications", customerToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Order ORD-") {
		t.Fatalf("buyer notifications: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/notifications/read", customerToken, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mark notifications read: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug+"/account/notifications", customerToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"read_at"`) {
		t.Fatalf("notifications not marked read: %d %s", resp.StatusCode, body)
	}

	// Company team: owner invites and removes a buyer account.
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug+"/account/team", customerToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"role":"owner"`) {
		t.Fatalf("team list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/team/invite", customerToken, map[string]any{
		"email": "teammate@portal.test", "display_name": "Teammate", "role": "buyer",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("team invite: %d %s", resp.StatusCode, body)
	}
	var inviteOutbox int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM buyer_email_outbox
		WHERE tenant_id = $1 AND template_key = 'buyer.team_invite' AND to_email = 'teammate@portal.test'`,
		tenantID).Scan(&inviteOutbox); err != nil {
		t.Fatalf("invite outbox: %v", err)
	}
	if inviteOutbox != 1 {
		t.Fatalf("invite outbox rows = %d", inviteOutbox)
	}
	var inviteOut struct {
		Data struct {
			InviteToken string `json:"invite_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &inviteOut)
	if inviteOut.Data.InviteToken == "" {
		t.Fatal("dev invite token missing")
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/accept-invite", "", map[string]any{
		"token": inviteOut.Data.InviteToken, "name": "Teammate", "password": "TeammatePass123",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("accept invite: %d %s", resp.StatusCode, body)
	}
	var teammate struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &teammate)
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug+"/account/team", customerToken, nil)
	if !strings.Contains(string(body), "teammate@portal.test") {
		t.Fatalf("teammate missing from team: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/public/storefront/"+slug+"/account/team/"+teammate.Data.ID, customerToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("remove teammate: %d %s", resp.StatusCode, body)
	}

	// A deposit link requires an enabled payment provider; none is configured here.
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/orders/"+orderOut.Data.ID+"/deposit-link", customerToken, map[string]any{})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("deposit without provider = %d, want 422: %s", resp.StatusCode, body)
	}

	// The same credentials work on the central portal and show the supplier and order.
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/portal/login", "", map[string]any{
		"email": "meena@portal.test", "password": "SuperSecret123",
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
		t.Fatalf("portal login did not set %s", portalSessionCookie)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/portal", portalToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"tenant_slug":"`+slug+`"`) {
		t.Fatalf("portal summary: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/portal/orders", portalToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "ORD-") || !strings.Contains(string(body), `"supplier_slug":"`+slug+`"`) {
		t.Fatalf("portal orders: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/portal/orders/"+orderOut.Data.ID, portalToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Portal Jersey") || !strings.Contains(string(body), `"invoices"`) {
		t.Fatalf("portal order detail: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/portal/logout", portalToken, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("portal logout: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/public/portal", portalToken, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("portal session after logout = %d, want 401", resp.StatusCode)
	}

	// A buyer can erase their login while the supplier keeps order history.
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/login", "", map[string]any{
		"email": "meena@portal.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("re-login before delete: %d %s", resp.StatusCode, body)
	}
	deleteToken := ""
	for _, cookie := range resp.Cookies() {
		if cookie.Name == customerSessionCookie {
			deleteToken = cookie.Value
		}
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/public/storefront/"+slug+"/account", deleteToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete account: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug+"/account", deleteToken, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("account after delete = %d, want 401", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodPost, "/api/v1/public/portal/login", "", map[string]any{
		"email": "meena@portal.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("portal login after account delete = %d, want 401", resp.StatusCode)
	}
	var ordersAfterDelete int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM sales_orders WHERE tenant_id = $1 AND customer_id = $2`,
		tenantID, accountOut.Data.CustomerID).Scan(&ordersAfterDelete); err != nil {
		t.Fatalf("count orders after delete: %v", err)
	}
	if ordersAfterDelete != 1 {
		t.Fatalf("orders after account delete = %d, want 1", ordersAfterDelete)
	}
}
