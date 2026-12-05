package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestUnitConversionsDirectInverseAndChain(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "units@sewio.test", "SuperSecret123", "Unit Owner", "Unit Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	createUnit := func(code, name string) string {
		resp, body := env.do(t, http.MethodPost, "/api/v1/units", token, map[string]any{"code": code, "name": name, "dimension": "weight"})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("unit %s: %d %s", code, resp.StatusCode, body)
		}
		var out struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &out)
		return out.Data.ID
	}
	kg := createUnit("KG-U", "Kilogram")
	roll := createUnit("ROLL-U", "Roll")
	pcs := createUnit("PCS-U", "Piece")

	resp, body := env.do(t, http.MethodPost, "/api/v1/units/conversions", token, map[string]any{
		"from_unit_id": roll, "to_unit_id": kg, "factor": "25",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("roll->kg: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/units/conversions", token, map[string]any{
		"from_unit_id": kg, "to_unit_id": pcs, "factor": "1000",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("kg->pcs: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/units/convert?from="+roll+"&to="+pcs+"&quantity=2", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"converted":"50000.0000"`) ||
		!strings.Contains(string(body), `"factor":"25000.0000000000"`) {
		t.Fatalf("chain: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/units/convert?from="+pcs+"&to="+roll+"&quantity=50000", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"converted":"2.0000"`) {
		t.Fatalf("inverse: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/units/convert?from="+kg+"&to="+kg+"&quantity=3", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"converted":"3.0000"`) {
		t.Fatalf("identity: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/units/conversions", token, nil)
	if resp.StatusCode != http.StatusOK || strings.Count(string(body), `"factor"`) != 2 {
		t.Fatalf("list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/units/conversions", token, map[string]any{
		"from_unit_id": kg, "to_unit_id": kg, "factor": "1",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("same unit: %d %s", resp.StatusCode, body)
	}
	var conversionID string
	if err := env.pool.QueryRow(ctx, `SELECT id FROM unit_conversions WHERE tenant_id=$1 AND from_unit_id=$2 AND to_unit_id=$3`,
		tenantID, roll, kg).Scan(&conversionID); err != nil {
		t.Fatal(err)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/units/conversions/"+conversionID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
}
