package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestVerticalRouteTemplates(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "vertical@sewio.test", "SuperSecret123", "Vertical Owner", "Vertical Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodGet, "/api/v1/vertical-templates", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Knitting unit") ||
		!strings.Contains(string(body), "Dyeing") || !strings.Contains(string(body), "Stitching line") {
		t.Fatalf("templates: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/vertical-templates/knitting/apply", token, map[string]any{})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"stages":3`) {
		t.Fatalf("apply knitting: %d %s", resp.StatusCode, body)
	}
	var applied struct {
		Data struct {
			RouteID string `json:"route_id"`
			Code    string `json:"route_code"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &applied)
	var stages int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM production_route_stages WHERE tenant_id=$1 AND route_id=$2`,
		tenantID, applied.Data.RouteID).Scan(&stages); err != nil {
		t.Fatalf("stages: %v", err)
	}
	if stages != 3 {
		t.Fatalf("stages = %d, want 3", stages)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/vertical-templates/dyeing/apply", token, map[string]any{})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"stages":5`) {
		t.Fatalf("apply dyeing: %d %s", resp.StatusCode, body)
	}
	var routes, audits int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM production_routes WHERE tenant_id=$1`, tenantID).Scan(&routes); err != nil {
		t.Fatalf("routes: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='production_route.created'`,
		tenantID).Scan(&audits); err != nil {
		t.Fatalf("audit: %v", err)
	}
	if routes != 2 || audits != 2 {
		t.Fatalf("routes=%d audit=%d", routes, audits)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/vertical-templates/nope/apply", token, map[string]any{})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown template = %d %s", resp.StatusCode, body)
	}
}
