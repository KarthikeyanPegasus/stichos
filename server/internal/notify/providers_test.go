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

func TestMailjetProvider(t *testing.T) {
	var gotUser, gotPass string
	var gotPayload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser, gotPass, _ = r.BasicAuth()
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("content type = %q", ct)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotPayload)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"SandboxMode":true,"Messages":[{"Status":"success","To":[{"MessageUUID":"uuid-123","MessageID":42}]}]}`))
	}))
	defer server.Close()

	sender := NewMailjet("api-key", "api-secret", "from@example.com", "Sewio", true)
	sender.Endpoint = server.URL
	id, err := sender.Send(context.Background(), Message{
		To: "buyer@example.com", Subject: "Order confirmed", Body: "Thanks!", Reference: "ref-1",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if id != "uuid-123" {
		t.Fatalf("message id = %q", id)
	}
	if gotUser != "api-key" || gotPass != "api-secret" {
		t.Fatalf("basic auth = %q/%q", gotUser, gotPass)
	}
	if gotPayload["SandboxMode"] != true {
		t.Fatalf("sandbox mode not set: %#v", gotPayload)
	}
	messages, ok := gotPayload["Messages"].([]any)
	if !ok || len(messages) != 1 {
		t.Fatalf("messages = %#v", gotPayload["Messages"])
	}
	msg, _ := messages[0].(map[string]any)
	from, _ := msg["From"].(map[string]any)
	to, _ := msg["To"].([]any)
	if from["Email"] != "from@example.com" || from["Name"] != "Sewio" {
		t.Fatalf("from = %#v", from)
	}
	if len(to) != 1 || to[0].(map[string]any)["Email"] != "buyer@example.com" {
		t.Fatalf("to = %#v", to)
	}
	if msg["Subject"] != "Order confirmed" || msg["TextPart"] != "Thanks!" || msg["CustomID"] != "ref-1" {
		t.Fatalf("message = %#v", msg)
	}
}

func TestMailjetProviderFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"ErrorMessage":"bad credentials"}`))
	}))
	defer server.Close()

	sender := NewMailjet("key", "secret", "from@example.com", "", false)
	sender.Endpoint = server.URL
	if _, err := sender.Send(context.Background(), Message{To: "buyer@example.com"}); err == nil {
		t.Fatal("expected mailjet status error")
	}

	unconfigured := NewMailjet("", "", "", "", false)
	if _, err := unconfigured.Send(context.Background(), Message{To: "buyer@example.com"}); err == nil {
		t.Fatal("expected unconfigured error")
	}
}
