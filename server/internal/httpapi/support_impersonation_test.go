package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSupportTicketLifecycleAndPlatformReply(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	requester := env.register(t, "support@sewio.test", "SuperSecret123", "Support Requester", "Support Works")
	token := requester.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/support/tickets", token, map[string]any{
		"subject": "Invoice PDF missing logo", "description": "The PDF shows no logo after upload.",
		"category": "bug", "priority": "high",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create ticket: %d %s", resp.StatusCode, body)
	}
	var ticketOut struct {
		Data supportTicket `json:"data"`
	}
	_ = json.Unmarshal(body, &ticketOut)
	ticket := ticketOut.Data
	if ticket.TicketNumber != "TKT-00001" || ticket.Status != "open" || ticket.Priority != "high" {
		t.Fatalf("unexpected ticket: %+v", ticket)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/support/tickets", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "TKT-00001") {
		t.Fatalf("list tickets: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/support/tickets/"+ticket.ID+"/messages", token,
		map[string]any{"body": "It happens on every invoice."})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "every invoice") {
		t.Fatalf("requester reply: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/support/tickets/"+ticket.ID, token,
		map[string]any{"status": "resolved"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"resolved"`) {
		t.Fatalf("resolve: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/support/tickets/"+ticket.ID+"/messages", token,
		map[string]any{"body": "Still broken after the update."})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"open"`) {
		t.Fatalf("requester reply reopens: %d %s", resp.StatusCode, body)
	}

	// Platform admin support view spans tenants.
	admin := env.register(t, "support-admin@sewio.test", "SuperSecret123", "Support Admin", "Admin Works")
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("grant platform admin: %v", err)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/support/tickets", admin.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "TKT-00001") {
		t.Fatalf("platform list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/support/tickets/"+ticket.ID, admin.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Still broken") {
		t.Fatalf("platform get: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/support/tickets/"+ticket.ID+"/messages",
		admin.Data.SessionToken, map[string]any{"body": "We are shipping a fix today."})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"author_role":"support"`) ||
		!strings.Contains(string(body), `"status":"pending"`) {
		t.Fatalf("platform reply: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/support/tickets/"+ticket.ID,
		admin.Data.SessionToken, map[string]any{"status": "closed"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"closed"`) {
		t.Fatalf("platform close: %d %s", resp.StatusCode, body)
	}
	// Closed tickets cannot be replied to until reopened.
	resp, body = env.do(t, http.MethodPost, "/api/v1/support/tickets/"+ticket.ID+"/messages", token,
		map[string]any{"body": "One more thing."})
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), "TICKET_CLOSED") {
		t.Fatalf("closed reply: %d %s", resp.StatusCode, body)
	}

	// Non-admin users cannot see the platform queue.
	resp, _ = env.do(t, http.MethodGet, "/api/v1/platform/support/tickets", token, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin platform support = %d, want 403", resp.StatusCode)
	}
}

func TestPlatformImpersonationIsAuditedAndTimeBoxed(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	target := env.register(t, "target@sewio.test", "SuperSecret123", "Target Owner", "Target Works")
	targetTenantID := target.Data.ActiveTenant.ID
	admin := env.register(t, "admin@sewio.test", "SuperSecret123", "Platform Admin", "Admin Works")
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("grant platform admin: %v", err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/impersonate", admin.Data.SessionToken, map[string]any{
		"tenant_id": targetTenantID, "reason": "Investigating support ticket TKT-00001", "minutes": 5,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("start impersonation: %d %s", resp.StatusCode, body)
	}
	var impOut struct {
		Data struct {
			SessionToken string `json:"session_token"`
			ExpiresAt    string `json:"expires_at"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &impOut)
	if impOut.Data.SessionToken == "" {
		t.Fatal("impersonation token missing")
	}
	impToken := impOut.Data.SessionToken

	resp, body = env.do(t, http.MethodGet, "/api/v1/auth/me", impToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"impersonating":true`) ||
		!strings.Contains(string(body), `"permissions":["*"]`) {
		t.Fatalf("impersonated /me: %d %s", resp.StatusCode, body)
	}

	// The session can act in the target workspace without membership.
	resp, body = env.do(t, http.MethodPost, "/api/v1/support/tickets", impToken, map[string]any{
		"subject": "Created while impersonating", "description": "This ticket proves tenant writes work.",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("impersonated write: %d %s", resp.StatusCode, body)
	}

	// An impersonation session loses platform-admin powers, so it cannot
	// start another impersonation or reach the platform console.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/impersonate", impToken, map[string]any{
		"tenant_id": targetTenantID, "reason": "Nested attempt", "minutes": 5,
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("nested impersonation = %d, want 403", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/platform/tenants", impToken, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("platform access while impersonating = %d, want 403", resp.StatusCode)
	}

	// Short reasons are rejected.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/impersonate", admin.Data.SessionToken, map[string]any{
		"tenant_id": targetTenantID, "reason": "x", "minutes": 5,
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("short reason: %d %s", resp.StatusCode, body)
	}

	// Time-box: an expired impersonation marker is rejected even if the
	// underlying session row has not expired yet.
	if _, err := env.pool.Exec(t.Context(), `
		UPDATE sessions SET impersonation_expires_at = now() - interval '1 minute'
		WHERE impersonated_by IS NOT NULL AND revoked_at IS NULL`); err != nil {
		t.Fatalf("expire impersonation: %v", err)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/auth/me", impToken, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired impersonation /me = %d, want 401", resp.StatusCode)
	}

	// Start a fresh session and end it explicitly.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/impersonate", admin.Data.SessionToken, map[string]any{
		"tenant_id": targetTenantID, "reason": "Closing the loop on the ticket", "minutes": 5,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("restart impersonation: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &impOut)
	impToken = impOut.Data.SessionToken
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/impersonate/end", impToken, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("end impersonation: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/auth/me", impToken, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("ended impersonation /me = %d, want 401", resp.StatusCode)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/impersonation-events", admin.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "platform.impersonation.started") ||
		!strings.Contains(string(body), "platform.impersonation.ended") {
		t.Fatalf("impersonation events: %d %s", resp.StatusCode, body)
	}

	// Audit rows live in the target workspace, not only on the platform.
	var auditCount int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM audit_logs
		WHERE tenant_id=$1 AND action LIKE 'platform.impersonation.%'`, targetTenantID).Scan(&auditCount); err != nil {
		t.Fatalf("audit count: %v", err)
	}
	if auditCount < 3 {
		t.Fatalf("target audit rows = %d, want at least 3", auditCount)
	}
	_ = time.Now()
}
