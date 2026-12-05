package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestCustomerPasswordReset(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "reset@sewio.test", "SuperSecret123", "Reset Owner", "Reset Works")
	token := registered.Data.SessionToken
	tenantID := registered.Data.ActiveTenant.ID
	var slug string
	if err := env.pool.QueryRow(t.Context(), `SELECT slug FROM tenants WHERE id=$1`, tenantID).Scan(&slug); err != nil {
		t.Fatalf("slug: %v", err)
	}
	resp, body := env.do(t, http.MethodPut, "/api/v1/settings/storefront", token, map[string]any{
		"enabled": true, "ordering_enabled": true, "headline": "Reset store",
		"accent_color": "#0071e3", "background_color": "#f5f5f7", "surface_color": "#ffffff",
		"text_color": "#1d1d1f", "font_family": "system", "corner_radius": 14,
		"min_order_value": "0", "lead_time_days": 7,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("storefront: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/register", "", map[string]any{
		"name": "Reset Buyer", "email": "buyer@reset.test", "password": "OldPassword123",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/forgot-password", "", map[string]any{
		"email": "buyer@reset.test",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("forgot: %d %s", resp.StatusCode, body)
	}
	var forgot struct {
		Data struct {
			ResetToken string `json:"reset_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &forgot); err != nil {
		t.Fatalf("decode forgot: %v", err)
	}
	if forgot.Data.ResetToken == "" {
		t.Fatal("dev reset token missing")
	}
	var outboxCount int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM buyer_email_outbox
		WHERE tenant_id = $1 AND template_key = 'buyer.password_reset' AND to_email = 'buyer@reset.test'`,
		tenantID).Scan(&outboxCount); err != nil {
		t.Fatalf("reset outbox: %v", err)
	}
	if outboxCount != 1 {
		t.Fatalf("reset outbox rows = %d", outboxCount)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/reset-password", "", map[string]any{
		"token": forgot.Data.ResetToken, "password": "NewPassword456",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reset: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/login", "", map[string]any{
		"email": "buyer@reset.test", "password": "OldPassword123",
	})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old password accepted after reset: %d", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/account/login", "", map[string]any{
		"email": "buyer@reset.test", "password": "NewPassword456",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("new password rejected: %d %s", resp.StatusCode, body)
	}
}
