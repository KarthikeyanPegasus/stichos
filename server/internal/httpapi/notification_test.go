package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sewio/sewio/internal/notifications"
)

func TestOutboxNotificationsAndPreferences(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "notify@sewio.test", "SuperSecret123", "Notify Owner", "Notify Works")
	token := registered.Data.SessionToken
	worker := notifications.NewWorker(env.pool)

	// customer.created is written to the outbox in the same transaction.
	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Notify Buyer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	if err := worker.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("notification worker: %v", err)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/notifications", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("notifications: %d %s", resp.StatusCode, body)
	}
	var list struct {
		Data []notification `json:"data"`
		Meta struct {
			UnreadCount int `json:"unread_count"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatalf("decode notifications: %v", err)
	}
	if len(list.Data) == 0 || list.Meta.UnreadCount == 0 {
		t.Fatalf("expected an unread notification: %s", body)
	}

	// Effective preferences include defaults for every event group before the
	// user has customised anything.
	resp, body = env.do(t, http.MethodGet, "/api/v1/notification-preferences", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("default preferences: %d %s", resp.StatusCode, body)
	}
	var defaults struct {
		Data []notificationPreference `json:"data"`
	}
	if err := json.Unmarshal(body, &defaults); err != nil {
		t.Fatalf("decode preferences: %v", err)
	}
	if len(defaults.Data) < len(defaultNotificationGroups) {
		t.Fatalf("expected default preferences for %d groups, got %d: %s", len(defaultNotificationGroups), len(defaults.Data), body)
	}
	for _, pref := range defaults.Data {
		if !pref.InApp || pref.Email || pref.Digest {
			t.Fatalf("unexpected default preference: %+v", pref)
		}
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/notifications/read-all", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("read all: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/notifications?unread=true", token, nil)
	if !strings.Contains(string(body), `"unread_count":0`) {
		t.Fatalf("unread count should be zero: %s", body)
	}

	// Disabling the customers event group suppresses further in-app rows.
	resp, body = env.do(t, http.MethodPatch, "/api/v1/notification-preferences", token, map[string]any{
		"event_group": "customer", "in_app": false, "email": false, "digest": false,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preference: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/notification-preferences", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"event_group":"customer","in_app":false`) {
		t.Fatalf("saved preference not returned: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Quiet Buyer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("second customer: %d %s", resp.StatusCode, body)
	}
	if err := worker.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("worker second run: %v", err)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/notifications", token, nil)
	var after struct {
		Data []notification `json:"data"`
	}
	_ = json.Unmarshal(body, &after)
	if len(after.Data) != len(list.Data) {
		t.Fatalf("preference did not suppress notification: before=%d after=%d", len(list.Data), len(after.Data))
	}

	// Tenant notification rules can disable an event entirely.
	resp, body = env.do(t, http.MethodPatch, "/api/v1/notification-rules", token, map[string]any{
		"event_key": "customer.created", "enabled": false, "channels": []string{"in_app"}, "priority": "normal",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rule: %d %s", resp.StatusCode, body)
	}
	// Re-enable user preference; the tenant rule should still suppress.
	resp, body = env.do(t, http.MethodPatch, "/api/v1/notification-preferences", token, map[string]any{
		"event_group": "customer", "in_app": true, "email": false, "digest": false,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preference re-enable: %d %s", resp.StatusCode, body)
	}
	env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Rule Buyer"})
	if err := worker.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("worker third run: %v", err)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/notifications", token, nil)
	var ruleAfter struct {
		Data []notification `json:"data"`
	}
	_ = json.Unmarshal(body, &ruleAfter)
	if len(ruleAfter.Data) != len(after.Data) {
		t.Fatalf("tenant rule did not suppress notification: %s", body)
	}
}
