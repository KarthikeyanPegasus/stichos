package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPlatformAdminTenantLifecycle(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "platform@sewio.test", "SuperSecret123", "Platform Admin", "Platform Works")

	resp, _ := env.do(t, http.MethodGet, "/api/v1/platform/tenants", reg.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin platform status = %d, want 403", resp.StatusCode)
	}
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, reg.Data.User.ID); err != nil {
		t.Fatalf("grant platform admin: %v", err)
	}
	resp, body := env.do(t, http.MethodGet, "/api/v1/auth/me", reg.Data.SessionToken, nil)
	if !strings.Contains(string(body), `"platform_admin":true`) {
		t.Fatalf("me missing platform admin: %s", body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/tenants", reg.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Platform Works") {
		t.Fatalf("tenants: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/metrics", reg.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("platform metrics: %d %s", resp.StatusCode, body)
	}
	var metrics struct {
		Data struct {
			Totals struct {
				Tenants int `json:"tenants"`
			} `json:"totals"`
			Series []struct {
				Month string `json:"month"`
			} `json:"series"`
			Plans []struct {
				Code string `json:"code"`
			} `json:"plans"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &metrics); err != nil {
		t.Fatalf("decode metrics: %v", err)
	}
	if metrics.Data.Totals.Tenants < 1 || len(metrics.Data.Series) != 12 || len(metrics.Data.Plans) == 0 {
		t.Fatalf("unexpected platform metrics: %s", body)
	}
	var slug string
	if err := env.pool.QueryRow(t.Context(), `SELECT slug FROM tenants WHERE display_name='Platform Works'`).Scan(&slug); err != nil {
		t.Fatalf("tenant slug: %v", err)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/tenants/"+slug, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"name":"Platform Works"`) {
		t.Fatalf("public tenant: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/tenants/nope-not-found", "", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown public tenant status = %d, want 404", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/coupons", reg.Data.SessionToken, map[string]any{
		"plan_code": "growth", "code": "TEST10", "discount_type": "percent", "discount_value": "10",
		"max_redemptions": 100, "description": "Launch offer",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create coupon: %d %s", resp.StatusCode, body)
	}
	var couponOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &couponOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/coupons/TEST10", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"discount_value":"10.0000"`) {
		t.Fatalf("public coupon: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/coupons", reg.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "TEST10") {
		t.Fatalf("list coupons: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/coupons/"+couponOut.Data.ID, reg.Data.SessionToken, map[string]any{"status": "inactive"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("deactivate coupon: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/public/coupons/TEST10", "", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("inactive public coupon status = %d, want 404", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/platform/coupons/"+couponOut.Data.ID, reg.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete coupon status = %d, want 204", resp.StatusCode)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/tenants", reg.Data.SessionToken, nil)
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &list)
	if len(list.Data) != 1 {
		t.Fatalf("tenant count = %d", len(list.Data))
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/tenants/"+list.Data[0].ID, reg.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"usage"`) ||
		!strings.Contains(string(body), `"subscription"`) || !strings.Contains(string(body), `"recent_audit"`) {
		t.Fatalf("tenant detail: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/tenants/"+list.Data[0].ID, reg.Data.SessionToken, map[string]any{
		"status": "suspended", "reason": "billing review",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "suspended") {
		t.Fatalf("suspend tenant: %d %s", resp.StatusCode, body)
	}
	// Suspended tenant can no longer access business APIs.
	resp, _ = env.do(t, http.MethodGet, "/api/v1/customers", reg.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusConflict && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("suspended tenant customer access status = %d", resp.StatusCode)
	}
}
