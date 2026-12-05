package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sewio/sewio/internal/auth"
)

func TestBuyerTeamInviteResendRevokeAndRoles(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "team@sewio.test", "SuperSecret123", "Team Owner", "Team Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()
	var slug string
	if err := env.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id=$1`, tenantID).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	resp, body := env.do(t, http.MethodPut, "/api/v1/settings/storefront", token, map[string]any{
		"enabled": true, "ordering_enabled": true, "headline": "Team Works",
		"accent_color": "#0071e3", "background_color": "#f5f5f7", "surface_color": "#ffffff",
		"text_color": "#1d1d1f", "font_family": "system", "corner_radius": 14,
		"min_order_value": "0", "lead_time_days": 7, "deposit_percent": 10,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("storefront: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/register", "", map[string]any{
		"name": "Team Buyer", "email": "team-buyer@example.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("buyer register: %d %s", resp.StatusCode, body)
	}
	buyerToken := ""
	for _, cookie := range resp.Cookies() {
		if cookie.Name == customerSessionCookie {
			buyerToken = cookie.Value
		}
	}
	if buyerToken == "" {
		t.Fatal("buyer register did not set a session cookie")
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/team/invite", buyerToken,
		map[string]any{"email": "viewer@example.test", "display_name": "Viewer", "role": "viewer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invite: %d %s", resp.StatusCode, body)
	}
	var inviteOut struct {
		Data struct {
			ID          string `json:"id"`
			InviteToken string `json:"invite_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &inviteOut); err != nil {
		t.Fatal(err)
	}
	if !env.cfg.ExposeDevTokens || inviteOut.Data.InviteToken == "" {
		t.Fatalf("invite token missing: %s", body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug+"/account/team", buyerToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"email_status":"queued"`) ||
		!strings.Contains(string(body), `"role":"viewer"`) {
		t.Fatalf("team list: %d %s", resp.StatusCode, body)
	}
	var team struct {
		Data struct {
			Invites []teamInvite `json:"invites"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &team); err != nil {
		t.Fatal(err)
	}
	if len(team.Data.Invites) != 1 {
		t.Fatalf("invites = %d", len(team.Data.Invites))
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/team/invites/"+inviteOut.Data.ID+"/resend",
		buyerToken, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"resent"`) ||
		strings.Contains(string(body), inviteOut.Data.InviteToken) {
		t.Fatalf("resend: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/public/storefront/"+slug+"/account/team/invites/"+inviteOut.Data.ID,
		buyerToken, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke invite = %d", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug+"/account/team", buyerToken, nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), "viewer@example.test") {
		t.Fatalf("revoked invite still listed: %d %s", resp.StatusCode, body)
	}

	var customerID string
	if err := env.pool.QueryRow(ctx, `SELECT customer_id FROM customer_accounts WHERE tenant_id=$1 LIMIT 1`, tenantID).Scan(&customerID); err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword("SuperSecret123")
	if err != nil {
		t.Fatal(err)
	}
	var memberID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO customer_accounts (tenant_id, customer_id, email, password_hash, display_name, role)
		VALUES ($1,$2,'member@example.test',$3,'Team Member','buyer') RETURNING id`,
		tenantID, customerID, hash).Scan(&memberID); err != nil {
		t.Fatal(err)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/public/storefront/"+slug+"/account/team/"+memberID,
		buyerToken, map[string]any{"role": "viewer"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("role update: %d %s", resp.StatusCode, body)
	}
	var role string
	if err := env.pool.QueryRow(ctx, `SELECT role FROM customer_accounts WHERE id=$1`, memberID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if role != "viewer" {
		t.Fatalf("role = %s", role)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/public/storefront/"+slug+"/account/team/"+memberID, buyerToken, nil)
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("remove member = %d", resp.StatusCode)
	}
	var active int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM customer_accounts WHERE id=$1 AND status='active'`, memberID).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active != 0 {
		t.Fatalf("removed member still active")
	}
}
