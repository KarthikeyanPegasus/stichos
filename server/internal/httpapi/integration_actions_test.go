package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPaymentLinkAndCalendarFeed(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "payments-calendar@sewio.test", "SuperSecret123", "Payment Owner", "Payment Works")
	token := registered.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Pay Customer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)

	today := time.Now().Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerOut.Data.ID, "invoice_date": today,
		"due_date": time.Now().AddDate(0, 0, 30).Format("2006-01-02"),
		"lines":    []map[string]string{{"description": "Consulting", "quantity": "1", "unit_rate": "500", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &invoiceOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/issue", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue invoice: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/payment-link", token, map[string]any{"provider": "razorpay"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "NOT_CONFIGURED") {
		t.Fatalf("payment link without provider: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/payment-link", token, map[string]any{"provider": "wire"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "INVALID") {
		t.Fatalf("payment link with bad provider: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/integrations/calendar/ical", token, map[string]any{
		"enabled": true, "config": map[string]string{"sync_direction": "publish"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save ical: %d %s", resp.StatusCode, body)
	}
	var icalOut struct {
		Data struct {
			Config struct {
				FeedToken string `json:"feed_token"`
			} `json:"config"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &icalOut)
	if icalOut.Data.Config.FeedToken == "" {
		t.Fatalf("ical feed token missing: %s", body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/calendar/feed/"+icalOut.Data.Config.FeedToken+".ics", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "BEGIN:VCALENDAR") {
		t.Fatalf("ical feed: %d %s", resp.StatusCode, body)
	}
	if contentType := resp.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "text/calendar") {
		t.Fatalf("ical content type = %q", contentType)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/calendar/feed/does-not-exist.ics", "", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown feed status = %d", resp.StatusCode)
	}
}
