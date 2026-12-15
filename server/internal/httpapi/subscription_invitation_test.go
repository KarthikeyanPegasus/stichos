package httpapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestSubscriptionsAndInvitations(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	if _, err := env.pool.Exec(t.Context(), `
		UPDATE platform_signup_defaults SET default_plan_code='starter', trial_days=14 WHERE singleton`); err != nil {
		t.Fatalf("seed starter defaults: %v", err)
	}
	registered := env.register(t, "admin@sewio.test", "SuperSecret123", "Admin Owner", "Admin Works")
	token := registered.Data.SessionToken
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, registered.Data.User.ID); err != nil {
		t.Fatalf("grant platform admin: %v", err)
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/settings/subscription", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"code":"starter"`) ||
		!strings.Contains(string(body), `"status":"trial"`) {
		t.Fatalf("subscription: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/plans", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"code":"growth"`) {
		t.Fatalf("plans: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/subscription/change", token, map[string]any{"plan_code": "growth"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"code":"growth"`) {
		t.Fatalf("change plan: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/invitations", token, map[string]any{
		"email": "operator@sewio.test", "role_code": "worker",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invite: %d %s", resp.StatusCode, body)
	}
	var invite struct {
		Data struct {
			ID        string `json:"id"`
			InviteURL string `json:"invite_url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &invite); err != nil {
		t.Fatalf("decode invite: %v", err)
	}
	u, err := url.Parse(invite.Data.InviteURL)
	if err != nil || u.Query().Get("token") == "" {
		t.Fatalf("invite url: %s (%v)", invite.Data.InviteURL, err)
	}
	inviteToken := u.Query().Get("token")

	resp, body = env.do(t, http.MethodPost, "/api/v1/invitations/accept", "", map[string]any{
		"token": inviteToken, "password": "OperatorPass123", "display_name": "Operator One",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("accept invite: %d %s", resp.StatusCode, body)
	}
	var accepted authBody
	_ = json.Unmarshal(body, &accepted)
	if accepted.Data.SessionToken == "" {
		t.Fatal("invitation acceptance did not start a session")
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/auth/me", accepted.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"roles":["Worker / Operator"]`) {
		t.Fatalf("accepted user me: %d %s", resp.StatusCode, body)
	}

	// The same invitation cannot be reused.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/invitations/accept", "", map[string]any{
		"token": inviteToken, "password": "OperatorPass123",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("reused invitation status = %d, want 422", resp.StatusCode)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/invitations", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"accepted"`) {
		t.Fatalf("invitation list: %d %s", resp.StatusCode, body)
	}

	// Revoke a fresh invitation.
	resp, body = env.do(t, http.MethodPost, "/api/v1/invitations", token, map[string]any{
		"email": "revoke@sewio.test", "role_code": "sales",
	})
	var second struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &second)
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/invitations/"+second.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke invitation status = %d", resp.StatusCode)
	}
}
