package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestPlatformPlanAndEntitlementAdministration(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "planadmin@sewio.test", "SuperSecret123", "Plan Admin", "Plan Works")
	token := reg.Data.SessionToken

	resp, _ := env.do(t, http.MethodGet, "/api/v1/platform/plans", token, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin plans status = %d", resp.StatusCode)
	}
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, reg.Data.User.ID); err != nil {
		t.Fatalf("grant admin: %v", err)
	}
	_, _ = env.pool.Exec(t.Context(), `DELETE FROM plans WHERE code='micro'`)
	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/plans", token, map[string]any{
		"code": "micro", "name": "Micro", "price": "999", "trial_days": 7,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create plan: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/platform/plans/micro/entitlements/users", token, map[string]any{
		"limit_value": 2, "enabled": true, "enforcement": "block",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set entitlement: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/plans/micro", token, map[string]any{
		"name": "Micro Plan", "status": "active",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update plan: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/plans", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"code":"micro"`) ||
		!strings.Contains(string(body), `"enforcement":"block"`) ||
		!strings.Contains(string(body), `"name":"Micro Plan"`) {
		t.Fatalf("list plans: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/subscription/change", token, map[string]any{"plan_code": "micro"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("switch plan: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/invitations", token, map[string]any{
		"email": "micro1@sewio.test", "role_code": "worker",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first invite: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/invitations", token, map[string]any{
		"email": "micro2@sewio.test", "role_code": "worker",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "LIMIT_EXCEEDED") {
		t.Fatalf("block enforcement: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/platform/plans/micro/entitlements/users", token, map[string]any{
		"limit_value": 2, "enabled": true, "enforcement": "overage",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set overage: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/invitations", token, map[string]any{
		"email": "micro2@sewio.test", "role_code": "worker",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("overage invite: %d %s", resp.StatusCode, body)
	}

}
