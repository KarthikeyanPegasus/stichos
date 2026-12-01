package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestMCPAPIKeys(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "mcp-agent@sewio.test", "SuperSecret123", "MCP Owner", "MCP Works")
	token := registered.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/settings/api-keys", token, map[string]any{
		"name": "Agent key", "scopes": []string{"customers.read"},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create api key: %d %s", resp.StatusCode, body)
	}
	var created struct {
		Data struct {
			ID     string `json:"id"`
			Key    string `json:"key"`
			Prefix string `json:"prefix"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &created)
	if !strings.HasPrefix(created.Data.Key, "sewio_") {
		t.Fatalf("api key = %q, want sewio_ prefix", created.Data.Key)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/api-keys", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Agent key") {
		t.Fatalf("list api keys: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), created.Data.Key) {
		t.Fatalf("api key secret must not be returned by list")
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/mcp", created.Data.Key, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "protocolVersion") {
		t.Fatalf("mcp initialize: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/mcp", created.Data.Key, map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/list",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "list_customers") {
		t.Fatalf("mcp tools/list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/mcp", created.Data.Key, map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{"name": "list_orders", "arguments": map[string]any{}},
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "lacks orders.read scope") {
		t.Fatalf("mcp scope enforcement: %d %s", resp.StatusCode, body)
	}

	resp, _ = env.do(t, http.MethodDelete, "/api/v1/settings/api-keys/"+created.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke api key status = %d", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/mcp", created.Data.Key, map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "initialize",
	})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked key mcp status = %d %s", resp.StatusCode, body)
	}
}
