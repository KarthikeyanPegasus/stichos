package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestHelpTopicsRoleGuideAndSampleData(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "help@sewio.test", "SuperSecret123", "Help Owner", "Help Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodGet, "/api/v1/help/topics", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "getting-started") ||
		!strings.Contains(string(body), "Orders and the board") || !strings.Contains(string(body), `"completed":false`) {
		t.Fatalf("help topics: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/help/topics/getting-started/complete", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("complete topic: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/help/topics", token, nil)
	if !strings.Contains(string(body), `"completed":true`) {
		t.Fatalf("topic not marked complete: %s", body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/onboarding/guide", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Owner quick start") ||
		!strings.Contains(string(body), `"completed_topics":1`) || !strings.Contains(string(body), `"sample_seeded":false`) {
		t.Fatalf("onboarding guide: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/onboarding/sample-data", token, map[string]any{})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"status":"created"`) {
		t.Fatalf("sample data: %d %s", resp.StatusCode, body)
	}
	var sampleOut struct {
		Data struct {
			OrderID string `json:"order_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &sampleOut)
	var customers, orders, lines int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM customers WHERE tenant_id=$1 AND name='Sample Buyer'`, tenantID).Scan(&customers); err != nil {
		t.Fatalf("sample customer: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM sales_orders WHERE tenant_id=$1 AND id=$2`, tenantID, sampleOut.Data.OrderID).Scan(&orders); err != nil {
		t.Fatalf("sample order: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM sales_order_lines WHERE tenant_id=$1 AND order_id=$2`, tenantID, sampleOut.Data.OrderID).Scan(&lines); err != nil {
		t.Fatalf("sample lines: %v", err)
	}
	if customers != 1 || orders != 1 || lines != 1 {
		t.Fatalf("sample customers=%d orders=%d lines=%d", customers, orders, lines)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/onboarding/sample-data", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "already_seeded") {
		t.Fatalf("repeat sample data: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/onboarding/guide", token, nil)
	if !strings.Contains(string(body), `"sample_seeded":true`) {
		t.Fatalf("guide did not reflect sample data: %s", body)
	}
}
