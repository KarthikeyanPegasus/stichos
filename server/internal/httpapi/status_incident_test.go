package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPublicStatusPageAndIncidentCommunication(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	admin := env.register(t, "status-admin@sewio.test", "SuperSecret123", "Status Admin", "Status Admin Works")
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("grant platform admin: %v", err)
	}
	member := env.register(t, "status-member@sewio.test", "SuperSecret123", "Status Member", "Status Member Works")

	resp, body := env.do(t, http.MethodGet, "/api/v1/public/status", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"operational"`) {
		t.Fatalf("initial public status: %d %s", resp.StatusCode, body)
	}

	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/incidents", member.Data.SessionToken, map[string]any{
		"title": "Should not work", "impact_summary": "Non-admin attempt to open an incident.",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin incident = %d, want 403", resp.StatusCode)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/incidents", admin.Data.SessionToken, map[string]any{
		"title": "Buyer portal sign-in failures", "severity": "major",
		"status": "investigating", "components": []string{"portal", "api"},
		"impact_summary": "Buyer portal sign-in is failing for some workspaces while we investigate.",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create incident: %d %s", resp.StatusCode, body)
	}
	var incidentOut struct {
		Data serviceIncident `json:"data"`
	}
	_ = json.Unmarshal(body, &incidentOut)
	incident := incidentOut.Data
	if incident.Status != "investigating" || len(incident.Updates) != 1 {
		t.Fatalf("unexpected incident: %+v", incident)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/public/status", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"major_outage"`) ||
		!strings.Contains(string(body), "Buyer portal sign-in failures") ||
		!strings.Contains(string(body), `"key":"portal","name":"Buyer portal","status":"major_outage"`) {
		t.Fatalf("public status during incident: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/incidents/"+incident.ID+"/updates",
		admin.Data.SessionToken, map[string]any{
			"status": "identified", "body": "The cause is an expired signing key; a fix is rolling out.",
		})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"identified"`) {
		t.Fatalf("incident update: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/incidents/"+incident.ID+"/updates",
		admin.Data.SessionToken, map[string]any{
			"status": "resolved", "body": "Signing keys were rotated and portal sign-in is healthy again.",
		})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"resolved"`) ||
		!strings.Contains(string(body), `"resolved_at"`) {
		t.Fatalf("incident resolve: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/public/status", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"operational"`) ||
		!strings.Contains(string(body), `"recent_incidents"`) ||
		!strings.Contains(string(body), "Signing keys were rotated") {
		t.Fatalf("public status after resolve: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/incidents", admin.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Buyer portal sign-in failures") ||
		!strings.Contains(string(body), "Signing keys were rotated") {
		t.Fatalf("platform incidents: %d %s", resp.StatusCode, body)
	}

	var auditCount int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM audit_logs WHERE action LIKE 'incident.%'`).Scan(&auditCount); err != nil {
		t.Fatalf("audit count: %v", err)
	}
	if auditCount < 3 {
		t.Fatalf("incident audit rows = %d, want at least 3", auditCount)
	}
}
