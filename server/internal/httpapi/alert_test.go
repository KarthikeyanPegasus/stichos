package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sewio/sewio/internal/alerts"
)

func TestAlertWorkerPlatformAPIsAndSecurityEvents(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	admin := env.register(t, "alerts-admin@sewio.test", "SuperSecret123", "Alert Admin", "Alert Works")
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("grant admin: %v", err)
	}
	token := admin.Data.SessionToken
	ctx := t.Context()

	// A failed staff sign-in writes an auditable security event.
	resp, _ := env.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": "alerts-admin@sewio.test", "password": "wrong-password",
	})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("failed login = %d, want 401", resp.StatusCode)
	}
	var failedAudit int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs WHERE action='auth.login_failed'`).Scan(&failedAudit); err != nil {
		t.Fatalf("failed login audit: %v", err)
	}
	if failedAudit != 1 {
		t.Fatalf("failed login audit rows = %d", failedAudit)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO audit_logs (action, entity_type) VALUES ('auth.login_failed','auth')`); err != nil {
		t.Fatalf("second failure: %v", err)
	}

	// Lower the threshold so the worker fires on the two failures.
	if _, err := env.pool.Exec(ctx, `
		UPDATE alert_rules SET threshold=2, window_minutes=15 WHERE key='failed_logins'`); err != nil {
		t.Fatalf("rule threshold: %v", err)
	}
	worker := alerts.NewWorker(env.pool, "", "")
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("alert worker: %v", err)
	}
	var alertID, alertStatus string
	if err := env.pool.QueryRow(ctx, `
		SELECT id, status FROM alert_events WHERE rule_key='failed_logins' ORDER BY created_at DESC LIMIT 1`).
		Scan(&alertID, &alertStatus); err != nil {
		t.Fatalf("alert event: %v", err)
	}
	if alertStatus != "open" {
		t.Fatalf("alert status = %s", alertStatus)
	}
	// Re-running in the same window does not duplicate the alert.
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("second worker run: %v", err)
	}
	var count int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM alert_events WHERE rule_key='failed_logins'`).Scan(&count); err != nil {
		t.Fatalf("alert count: %v", err)
	}
	if count != 1 {
		t.Fatalf("duplicate alerts = %d", count)
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/platform/alerts", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Repeated sign-in failures") ||
		!strings.Contains(string(body), `"status":"open"`) {
		t.Fatalf("list alerts: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/alerts/"+alertID, token,
		map[string]any{"status": "acknowledged"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("acknowledge: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/alerts/"+alertID, token,
		map[string]any{"status": "resolved"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resolve: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/alert-rules", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "failed_logins") {
		t.Fatalf("rules: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/security-events?limit=100", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "auth.login_failed") ||
		!strings.Contains(string(body), `"action"`) {
		t.Fatalf("security events: %d %s", resp.StatusCode, body)
	}
	var eventsOut struct {
		Data []map[string]any `json:"data"`
	}
	_ = json.Unmarshal(body, &eventsOut)
	if len(eventsOut.Data) < 2 {
		t.Fatalf("security events = %d", len(eventsOut.Data))
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/platform/security-events", admin.Data.SessionToken+"x", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad token security events = %d", resp.StatusCode)
	}
}
