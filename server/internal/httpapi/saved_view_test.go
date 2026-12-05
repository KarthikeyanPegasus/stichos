package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestSavedViewsForOrderBoard(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "views@sewio.test", "SuperSecret123", "View Owner", "View Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/saved-views", token, map[string]any{
		"entity_type": "orders", "name": "Production backlog",
		"filters": map[string]any{"status": "in_production", "view": "board"}, "is_shared": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create view: %d %s", resp.StatusCode, body)
	}
	var viewOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &viewOut)
	if viewOut.Data.ID == "" {
		t.Fatal("view id missing")
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/saved-views?entity_type=orders", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Production backlog") ||
		!strings.Contains(string(body), `"is_shared":true`) || !strings.Contains(string(body), `"view":"board"`) {
		t.Fatalf("list views: %d %s", resp.StatusCode, body)
	}
	// Re-saving with the same name updates rather than duplicates.
	resp, body = env.do(t, http.MethodPost, "/api/v1/saved-views", token, map[string]any{
		"entity_type": "orders", "name": "Production backlog",
		"filters": map[string]any{"status": "delivered", "view": "list"}, "is_shared": false,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("update view: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/saved-views?entity_type=orders", token, nil)
	if strings.Count(string(body), "Production backlog") != 1 || !strings.Contains(string(body), `"view":"list"`) {
		t.Fatalf("view not updated in place: %s", body)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/saved-views/"+viewOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete view = %d, want 204", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/saved-views?entity_type=orders", token, nil)
	if strings.Contains(string(body), "Production backlog") {
		t.Fatalf("view still present: %s", body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/saved-views", token, map[string]any{
		"entity_type": "orders", "name": "x", "filters": map[string]any{},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("short name: %d %s", resp.StatusCode, body)
	}
}
