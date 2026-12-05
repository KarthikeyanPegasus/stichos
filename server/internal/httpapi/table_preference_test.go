package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestTableColumnPreferences(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "columns@sewio.test", "SuperSecret123", "Columns Owner", "Columns Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodGet, "/api/v1/table-preferences/orders", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"columns":null`) {
		t.Fatalf("initial preference: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/table-preferences/orders", token, map[string]any{
		"columns": []string{"order", "customer", "status", "amount"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save preference: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/table-preferences/orders", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status"`) ||
		!strings.Contains(string(body), `"amount"`) || strings.Contains(string(body), `"received"`) {
		t.Fatalf("saved preference: %d %s", resp.StatusCode, body)
	}
	columns := make([]string, 51)
	for i := range columns {
		columns[i] = "column"
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/table-preferences/orders", token, map[string]any{"columns": columns})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("too many columns: %d %s", resp.StatusCode, body)
	}
}
