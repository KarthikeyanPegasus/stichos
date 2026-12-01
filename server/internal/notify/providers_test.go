package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWebhookProvider(t *testing.T) {
	var gotToken, gotTo, gotReference string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("Authorization")
		var payload map[string]string
		_ = json.NewDecoder(r.Body).Decode(&payload)
		gotTo = payload["to"]
		gotReference = payload["reference"]
		w.Header().Set("X-Message-ID", "provider-123")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	sender := NewWebhook("sms", server.URL, "secret")
	id, err := sender.Send(context.Background(), Message{To: "+919000000000", Subject: "Alert", Body: "Stock low", Reference: "ref-1"})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if id != "provider-123" || gotToken != "Bearer secret" || gotTo != "+919000000000" || gotReference != "ref-1" {
		t.Fatalf("unexpected request: id=%s token=%s to=%s ref=%s", id, gotToken, gotTo, gotReference)
	}
}

func TestWebhookProviderFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()
	if _, err := NewWebhook("whatsapp", server.URL, "").Send(context.Background(), Message{To: "+1"}); err == nil {
		t.Fatal("expected provider status error")
	}
}
