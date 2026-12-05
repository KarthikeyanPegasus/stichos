package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCustomerAddressesContactsCommunicationsAndOrderConfirmation(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "profile@sewio.test", "SuperSecret123", "Profile Owner", "Profile Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Address Buyer", "customer_type": "business", "email": "buyer@address.test",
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

	resp, body = env.do(t, http.MethodPost, "/api/v1/customers/"+customerID+"/addresses", token, map[string]any{
		"address_type": "billing", "line1": "12 Mill Road", "city": "Tiruppur",
		"state_code": "33", "postal_code": "641601", "is_default": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("address: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers/"+customerID+"/addresses", token, map[string]any{
		"address_type": "shipping", "line1": "Plot 4, SIDCO", "city": "Tiruppur",
		"state_code": "33", "is_default": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("shipping address: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/customers/"+customerID+"/addresses", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Mill Road") ||
		!strings.Contains(string(body), "SIDCO") {
		t.Fatalf("list addresses: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/customers/"+customerID+"/contacts", token, map[string]any{
		"name": "Meena Buyer", "designation": "Purchase", "phone": "+919876543210",
		"email": "meena@address.test", "is_primary": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("contact: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/customers/"+customerID+"/contacts", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Meena Buyer") {
		t.Fatalf("list contacts: %d %s", resp.StatusCode, body)
	}

	today := time.Now().Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers/"+customerID+"/communications", token, map[string]any{
		"channel": "call", "direction": "outbound", "subject": "Delivery schedule",
		"body": "Agreed to move delivery by two days.", "occurred_at": today,
		"follow_up_at": today,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("communication: %d %s", resp.StatusCode, body)
	}
	var commOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &commOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/customers/"+customerID+"/communications", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Delivery schedule") ||
		!strings.Contains(string(body), `"follow_up_done":false`) {
		t.Fatalf("list communications: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch,
		"/api/v1/customers/"+customerID+"/communications/"+commOut.Data.ID, token,
		map[string]any{"follow_up_done": true})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("complete follow-up: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/customers/"+customerID+"/communications", token, nil)
	if !strings.Contains(string(body), `"follow_up_done":true`) {
		t.Fatalf("follow-up not completed: %s", body)
	}

	// Order confirmation PDF and email.
	promised := time.Now().AddDate(0, 0, 7).Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
		"customer_id": customerID, "received_date": today, "promised_delivery_date": promised,
		"customer_po_number": "BUYER-PO-9", "shipping_terms": "Ex-works Tiruppur",
		"lines": []map[string]string{{"description": "Cotton fabric", "quantity": "100",
			"unit": "m", "unit_rate": "10.00", "tax_rate": "5"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("order: %d %s", resp.StatusCode, body)
	}
	var orderOut struct {
		Data salesOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &orderOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/orders/"+orderOut.Data.ID+"/confirmation", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("order confirmation PDF: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders/"+orderOut.Data.ID+"/send-confirmation", token, map[string]any{})
	if resp.StatusCode != http.StatusAccepted || !strings.Contains(string(body), `"status":"queued"`) ||
		!strings.Contains(string(body), "buyer@address.test") {
		t.Fatalf("send confirmation: %d %s", resp.StatusCode, body)
	}
	var outboxCount, communicationCount int
	var sentAt *time.Time
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM buyer_email_outbox
		WHERE tenant_id=$1 AND template_key='buyer.order_confirmation'`, tenantID).Scan(&outboxCount); err != nil {
		t.Fatalf("outbox count: %v", err)
	}
	if err := env.pool.QueryRow(t.Context(), `
		SELECT confirmation_sent_at FROM sales_orders WHERE tenant_id=$1 AND id=$2`,
		tenantID, orderOut.Data.ID).Scan(&sentAt); err != nil {
		t.Fatalf("confirmation_sent_at: %v", err)
	}
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM customer_communications
		WHERE tenant_id=$1 AND customer_id=$2 AND subject LIKE 'Order confirmation%'`,
		tenantID, customerID).Scan(&communicationCount); err != nil {
		t.Fatalf("communication count: %v", err)
	}
	if outboxCount != 1 || sentAt == nil || communicationCount != 1 {
		t.Fatalf("outbox=%d sentAt=%v communications=%d", outboxCount, sentAt, communicationCount)
	}
}
