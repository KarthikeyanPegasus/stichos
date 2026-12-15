package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPlanEntitlementEnforcement(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "entitlements@sewio.test", "SuperSecret123", "Entitlement Owner", "Entitlement Works")
	token := reg.Data.SessionToken
	// Plan changes are a platform-administrator operation; grant admin for
	// this test of administrative limit enforcement.
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, reg.Data.User.ID); err != nil {
		t.Fatalf("grant platform admin: %v", err)
	}
	// New test workspaces default to the enterprise plan; this test exercises
	// the Starter limits, so downgrade before making requests.
	if _, err := env.pool.Exec(t.Context(), `
		UPDATE subscriptions s SET plan_id = p.id
		FROM plans p WHERE p.code = 'starter' AND s.tenant_id = $1`, reg.Data.ActiveTenant.ID); err != nil {
		t.Fatalf("set starter plan: %v", err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/locations", token, map[string]any{"name": "First location"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first location: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/locations", token, map[string]any{"name": "Second location"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "LIMIT_EXCEEDED") {
		t.Fatalf("location limit: %d %s", resp.StatusCode, body)
	}

	// Starter plan allows five users; the owner occupies one seat.
	for i := 1; i <= 4; i++ {
		resp, body = env.do(t, http.MethodPost, "/api/v1/invitations", token, map[string]any{
			"email": "seat" + string(rune('0'+i)) + "@sewio.test", "role_code": "worker",
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("invite %d: %d %s", i, resp.StatusCode, body)
		}
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/invitations", token, map[string]any{
		"email": "seat5@sewio.test", "role_code": "worker",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "LIMIT_EXCEEDED") {
		t.Fatalf("seat limit: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/subscription/change", token, map[string]any{"plan_code": "enterprise"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upgrade: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/locations", token, map[string]any{"name": "Second location"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("enterprise location: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/invitations", token, map[string]any{
		"email": "seat5@sewio.test", "role_code": "worker",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("enterprise invite: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/subscription/change", token, map[string]any{"plan_code": "starter"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "LIMIT_EXCEEDED") {
		t.Fatalf("downgrade guard: %d %s", resp.StatusCode, body)
	}
}

func TestProductionDefaultRouteAndRouteLifecycle(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "routing@sewio.test", "SuperSecret123", "Routing Owner", "Routing Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/production/routes", token, map[string]any{
		"name": "Default two stage", "stages": []map[string]any{
			{"name": "Cutting", "sequence": 1}, {"name": "Stitching", "sequence": 2},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("route: %d %s", resp.StatusCode, body)
	}
	var routeOut struct {
		Data productionRoute `json:"data"`
	}
	_ = json.Unmarshal(body, &routeOut)
	routeID := routeOut.Data.ID
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/preferences", token, map[string]any{
		"production.default_route_id": routeID,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("default route preference: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders", token, map[string]any{
		"description": "Uses default route", "target_quantity": "10",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("work order: %d %s", resp.StatusCode, body)
	}
	var woOut struct {
		Data workOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &woOut)
	if len(woOut.Data.Stages) != 2 || woOut.Data.RouteID == nil || *woOut.Data.RouteID != routeID {
		t.Fatalf("default route not applied: %+v", woOut.Data)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/production/routes/"+routeID, token, map[string]any{
		"name": "Renamed route", "status": "inactive",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update route: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/production/routes/"+routeID, token, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("delete in-use route: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/production/routes", token, map[string]any{
		"name": "Unused route", "stages": []map[string]any{{"name": "Only stage", "sequence": 1}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("unused route: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &routeOut)
	resp, body = env.do(t, http.MethodDelete, "/api/v1/production/routes/"+routeOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete route: %d %s", resp.StatusCode, body)
	}
}
