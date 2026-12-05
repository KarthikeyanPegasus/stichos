package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sewio/sewio/internal/webhooks"
)

func TestWebhookSubscriptionDeliveryAndLog(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "webhook@sewio.test", "SuperSecret123", "Webhook Owner", "Webhook Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var mu sync.Mutex
	received := 0
	var signature string
	var body []byte
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		received++
		signature = r.Header.Get("X-Sewio-Signature")
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer receiver.Close()

	resp, respBody := env.do(t, http.MethodPost, "/api/v1/webhook-subscriptions", token, map[string]any{
		"url": receiver.URL, "secret": "super-secret-value-123",
		"description": "Zapier order sync", "event_keys": []string{"order.reordered"}, "enabled": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create subscription: %d %s", resp.StatusCode, respBody)
	}
	var subOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(respBody, &subOut)

	if _, err := env.pool.Exec(ctx, `
		INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
		VALUES ($1,'order.reordered','sales_order',gen_random_uuid(),'{"order_number":"SO-999"}')`,
		tenantID); err != nil {
		t.Fatalf("outbox: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
		VALUES ($1,'invoice.issued','sales_invoice',gen_random_uuid(),'{}')`, tenantID); err != nil {
		t.Fatalf("outbox filtered: %v", err)
	}
	worker := webhooks.NewWorker(env.pool, nil)
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("worker: %v", err)
	}
	mu.Lock()
	got, gotSignature, gotBody := received, signature, body
	mu.Unlock()
	if got != 1 {
		t.Fatalf("webhook deliveries = %d, want 1 (event filter)", got)
	}
	mac := hmac.New(sha256.New, []byte("super-secret-value-123"))
	mac.Write(gotBody)
	if gotSignature != hex.EncodeToString(mac.Sum(nil)) {
		t.Fatalf("signature mismatch: %s", gotSignature)
	}
	if !strings.Contains(string(gotBody), "order.reordered") || !strings.Contains(string(gotBody), "SO-999") {
		t.Fatalf("payload: %s", gotBody)
	}

	resp, respBody = env.do(t, http.MethodGet, "/api/v1/webhook-subscriptions/"+subOut.Data.ID+"/deliveries", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(respBody), `"status":"delivered"`) ||
		!strings.Contains(string(respBody), "order.reordered") {
		t.Fatalf("deliveries: %d %s", resp.StatusCode, respBody)
	}

	// Test delivery endpoint queues one more delivery.
	resp, respBody = env.do(t, http.MethodPost, "/api/v1/webhook-subscriptions/"+subOut.Data.ID+"/test", token, map[string]any{})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("test delivery: %d %s", resp.StatusCode, respBody)
	}
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("worker test delivery: %v", err)
	}
	mu.Lock()
	if received != 2 {
		mu.Unlock()
		t.Fatalf("test delivery not received, count=%d", received)
	}
	mu.Unlock()
}
