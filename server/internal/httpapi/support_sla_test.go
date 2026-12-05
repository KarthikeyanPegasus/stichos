package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestSupportSLAComplianceTrackingAndSummary(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "sla@sewio.test", "SuperSecret123", "SLA Owner", "SLA Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()
	if _, err := env.pool.Exec(ctx, `INSERT INTO platform_admins (user_id) VALUES ($1)`, reg.Data.User.ID); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/support/tickets", token, map[string]any{
		"subject": "Urgent production issue", "description": "The main stitching line is blocked",
		"category": "bug", "priority": "urgent",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create ticket: %d %s", resp.StatusCode, body)
	}
	var ticketOut struct {
		Data supportTicket `json:"data"`
	}
	if err := json.Unmarshal(body, &ticketOut); err != nil {
		t.Fatal(err)
	}
	ticket := ticketOut.Data
	if ticket.SLAState != "on_track" || ticket.FirstResponseDueAt == nil || ticket.ResolutionDueAt == nil ||
		ticket.FirstResponseDueAt.Sub(ticket.CreatedAt).Hours() < 0.9 ||
		ticket.ResolutionDueAt.Sub(ticket.CreatedAt).Hours() < 7.9 {
		t.Fatalf("ticket SLA = %+v", ticket)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/support/tickets/"+ticket.ID+"/messages", token,
		map[string]any{"body": "We are investigating the line now."})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"first_response_at"`) {
		t.Fatalf("support reply: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/support/tickets/"+ticket.ID, token,
		map[string]any{"status": "resolved"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"sla_state":"met"`) {
		t.Fatalf("resolve ticket: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/support/tickets", token, map[string]any{
		"subject": "Old low priority ticket", "description": "This ticket has been waiting too long",
		"category": "general", "priority": "low",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("second ticket: %d %s", resp.StatusCode, body)
	}
	var second struct {
		Data supportTicket `json:"data"`
	}
	if err := json.Unmarshal(body, &second); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		UPDATE support_tickets SET created_at=now()-interval '10 days',
		  first_response_due_at=now()-interval '9 days', resolution_due_at=now()-interval '8 days'
		WHERE tenant_id=$1 AND id=$2`, tenantID, second.Data.ID); err != nil {
		t.Fatal(err)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/support/tickets", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"sla_state":"breached"`) {
		t.Fatalf("breached list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/support/sla", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tenant sla: %d %s", resp.StatusCode, body)
	}
	var summary struct {
		Data supportSLASummary `json:"data"`
	}
	if err := json.Unmarshal(body, &summary); err != nil {
		t.Fatal(err)
	}
	if summary.Data.Total != 2 || summary.Data.Breached != 1 || summary.Data.Met != 1 ||
		summary.Data.Open != 1 || summary.Data.FirstResponseRate <= 0 {
		t.Fatalf("tenant sla summary = %+v", summary.Data)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/support/sla", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"breached":1`) {
		t.Fatalf("platform sla: %d %s", resp.StatusCode, body)
	}
}
