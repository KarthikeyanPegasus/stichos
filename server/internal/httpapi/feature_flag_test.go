package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestFeatureFlagsRolloutPlanAndOverrides(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	tenant := env.register(t, "flags@sewio.test", "SuperSecret123", "Flags Owner", "Flags Works")
	admin := env.register(t, "flags-admin@sewio.test", "SuperSecret123", "Flags Admin", "Flags Admin Works")
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("admin: %v", err)
	}
	token := tenant.Data.SessionToken
	adminToken := admin.Data.SessionToken
	tenantID := tenant.Data.ActiveTenant.ID
	var planCode string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT p.code FROM subscriptions s JOIN plans p ON p.id=s.plan_id
		WHERE s.tenant_id=$1 ORDER BY s.created_at DESC LIMIT 1`, tenantID).Scan(&planCode); err != nil {
		t.Fatalf("plan: %v", err)
	}

	flags := []map[string]any{
		{"key": "rollout_all", "name": "Rollout all", "default_enabled": false, "rollout_percent": 100},
		{"key": "off_flag", "name": "Off flag", "default_enabled": false, "rollout_percent": 0},
		{"key": "plan_flag", "name": "Plan flag", "default_enabled": false, "rollout_percent": 0, "plan_codes": []string{planCode}},
	}
	for _, flag := range flags {
		resp, body := env.do(t, http.MethodPost, "/api/v1/platform/feature-flags", adminToken, flag)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create flag %v: %d %s", flag["key"], resp.StatusCode, body)
		}
	}
	resp, body := env.do(t, http.MethodGet, "/api/v1/features", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"key":"rollout_all","name":"Rollout all"`) ||
		!strings.Contains(string(body), `"source":"rollout"`) || !strings.Contains(string(body), `"source":"plan"`) {
		t.Fatalf("tenant flags: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data []struct {
			Key     string `json:"key"`
			Enabled bool   `json:"enabled"`
			Source  string `json:"source"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &out)
	byKey := map[string]bool{}
	for _, flag := range out.Data {
		byKey[flag.Key] = flag.Enabled
	}
	if !byKey["rollout_all"] || byKey["off_flag"] || !byKey["plan_flag"] {
		t.Fatalf("evaluation: %+v", byKey)
	}

	resp, body = env.do(t, http.MethodPut, "/api/v1/platform/tenants/"+tenantID+"/features/rollout_all", adminToken,
		map[string]any{"enabled": false})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("override: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/features", token, nil)
	_ = json.Unmarshal(body, &out)
	overridden := false
	for _, flag := range out.Data {
		if flag.Key == "rollout_all" && !flag.Enabled && flag.Source == "override" {
			overridden = true
		}
	}
	if !overridden {
		t.Fatalf("override not applied: %s", body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/feature-flags", adminToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "rollout_all") {
		t.Fatalf("platform list: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/platform/feature-flags/rollout_all", adminToken, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete flag = %d", resp.StatusCode)
	}
}
