package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestEmailVerificationAndPasswordReset(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "recovery@sewio.test", "SuperSecret123", "Recovery Owner", "Recovery Works")
	token := reg.Data.SessionToken

	// The register response exposes the verification token only in non-production.
	resp, body := env.do(t, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"email": "verify@sewio.test", "password": "SuperSecret123", "display_name": "Verify", "business_name": "Verify Works",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register: %d %s", resp.StatusCode, body)
	}
	var registered authBody
	var raw struct {
		Data struct {
			VerificationToken string `json:"verification_token"`
			SessionToken      string `json:"session_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &raw)
	registered.Data.SessionToken = raw.Data.SessionToken
	if raw.Data.VerificationToken == "" {
		t.Fatal("expected a dev verification token")
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/verify-email", "", map[string]string{"token": raw.Data.VerificationToken})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("verify email: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/auth/me", raw.Data.SessionToken, nil)
	if !strings.Contains(string(body), `"email_verified":true`) {
		t.Fatalf("email not verified: %s", body)
	}
	// Reusing the verification token fails.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/auth/verify-email", "", map[string]string{"token": raw.Data.VerificationToken})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("reused verification status = %d, want 422", resp.StatusCode)
	}

	// Forgot/reset password; old sessions are revoked.
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/forgot-password", "", map[string]string{"email": "recovery@sewio.test"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("forgot: %d %s", resp.StatusCode, body)
	}
	var forgot struct {
		Data struct {
			ResetToken string `json:"reset_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &forgot)
	if forgot.Data.ResetToken == "" {
		t.Fatal("expected reset token")
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/reset-password", "", map[string]string{
		"token": forgot.Data.ResetToken, "password": "NewPassword123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reset: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/auth/me", token, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old session status = %d, want 401", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "recovery@sewio.test", "password": "SuperSecret123"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old password status = %d, want 401", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "recovery@sewio.test", "password": "NewPassword123"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("new password login: %d %s", resp.StatusCode, body)
	}
}
