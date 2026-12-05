package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestWarehouseBinsAndDirectedPutAway(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "bins@sewio.test", "SuperSecret123", "Bin Owner", "Bin Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var warehouseID, materialID string
	if err := env.pool.QueryRow(ctx, `INSERT INTO warehouses (tenant_id, code, name, status) VALUES ($1,'BIN','Bin store','active') RETURNING id`, tenantID).Scan(&warehouseID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO materials (tenant_id, code, name, standard_cost) VALUES ($1,'MAT-BIN','Bin yarn',10) RETURNING id`, tenantID).Scan(&materialID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `INSERT INTO inventory_balances (tenant_id, material_id, location_id, on_hand_quantity, reserved_quantity) VALUES ($1,$2,$3,100,0)`,
		tenantID, materialID, warehouseID); err != nil {
		t.Fatal(err)
	}
	resp, body := env.do(t, http.MethodPost, "/api/v1/warehouses/"+warehouseID+"/bins", token, map[string]any{
		"code": "B1", "name": "Bin 1", "capacity_quantity": "50", "default_material_id": materialID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("bin1: %d %s", resp.StatusCode, body)
	}
	var binOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &binOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/warehouses/"+warehouseID+"/bins", token, map[string]any{
		"code": "B2", "name": "Bin 2", "capacity_quantity": "100",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("bin2: %d %s", resp.StatusCode, body)
	}
	var bin2 struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &bin2)

	resp, body = env.do(t, http.MethodGet, "/api/v1/warehouses/"+warehouseID+"/bins", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"available_capacity":"50.00"`) {
		t.Fatalf("bins: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/warehouses/"+warehouseID+"/put-away/suggestions?material_id="+materialID+"&quantity=60", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"preferred":true`) ||
		!strings.Contains(string(body), `"suggested_quantity":"50.00"`) ||
		!strings.Contains(string(body), `"suggested_quantity":"10.00"`) {
		t.Fatalf("suggestions: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/warehouses/"+warehouseID+"/put-away", token, map[string]any{
		"material_id": materialID, "bin_id": binOut.Data.ID, "quantity": "40",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("put away: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/warehouses/"+warehouseID+"/bin-stock", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"quantity":"40.000000"`) {
		t.Fatalf("bin stock: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/warehouses/"+warehouseID+"/put-away", token, map[string]any{
		"material_id": materialID, "bin_id": binOut.Data.ID, "quantity": "20",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "CAPACITY_EXCEEDED") {
		t.Fatalf("capacity: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/warehouses/"+warehouseID+"/put-away", token, map[string]any{
		"material_id": materialID, "bin_id": bin2.Data.ID, "quantity": "60",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("put away 2: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/warehouses/"+warehouseID+"/put-away", token, map[string]any{
		"material_id": materialID, "bin_id": bin2.Data.ID, "quantity": "1",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "INSUFFICIENT_STOCK") {
		t.Fatalf("stock guard: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/warehouses/"+warehouseID+"/bins/"+binOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("delete non-empty bin = %d", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/warehouses/"+warehouseID+"/bins/"+bin2.Data.ID, token,
		map[string]any{"capacity_quantity": "200"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update bin: %d %s", resp.StatusCode, body)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='inventory.put_away'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 2 {
		t.Fatalf("audits = %d", audits)
	}
}
