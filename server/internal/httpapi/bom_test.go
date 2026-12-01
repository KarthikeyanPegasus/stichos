package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func TestBOMAndMRP(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "bom@sewio.test", "SuperSecret123", "BOM Owner", "BOM Works")
	token := registered.Data.SessionToken

	resp, body := env.do(t, http.MethodGet, "/api/v1/units", token, nil)
	var unitsOut struct {
		Data []uom `json:"data"`
	}
	_ = json.Unmarshal(body, &unitsOut)
	kgID := ""
	warehouseID := ""
	for _, u := range unitsOut.Data {
		if u.Code == "KG" {
			kgID = u.ID
		}
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/warehouses", token, map[string]any{"name": "Main"})
	var wh struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &wh)
	warehouseID = wh.Data.ID

	resp, body = env.do(t, http.MethodPost, "/api/v1/products", token, map[string]any{"sku": "BOM-1", "name": "Knitted Roll"})
	var productOut struct {
		Data product `json:"data"`
	}
	_ = json.Unmarshal(body, &productOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/materials", token, map[string]any{
		"code": "YRN-BOM", "name": "BOM Yarn", "base_unit_id": kgID, "standard_cost": "50",
	})
	var materialOut struct {
		Data material `json:"data"`
	}
	_ = json.Unmarshal(body, &materialOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/receipts", token, map[string]any{
		"material_id": materialOut.Data.ID, "location_id": warehouseID, "quantity": "10",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("receipt: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/products/"+productOut.Data.ID+"/boms", token, map[string]any{
		"yield_quantity": "1",
		"lines": []map[string]string{{
			"material_id": materialOut.Data.ID, "quantity_per_yield": "2", "waste_percent": "10",
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("BOM: %d %s", resp.StatusCode, body)
	}
	var bomOut struct {
		Data bom `json:"data"`
	}
	_ = json.Unmarshal(body, &bomOut)
	if len(bomOut.Data.Lines) != 1 {
		t.Fatalf("BOM lines: %+v", bomOut.Data)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/boms/"+bomOut.Data.ID+"/release", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"released"`) {
		t.Fatalf("release BOM: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/boms/"+bomOut.Data.ID+"/requirements?quantity=5", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("requirements: %d %s", resp.StatusCode, body)
	}
	var reqOut struct {
		Data struct {
			Materials []requirementRow `json:"materials"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &reqOut)
	if len(reqOut.Data.Materials) != 1 {
		t.Fatalf("requirements rows: %+v", reqOut.Data)
	}
	row := reqOut.Data.Materials[0]
	if !decimal.RequireFromString(row.Gross).Equal(decimal.RequireFromString("11")) {
		t.Fatalf("gross = %s, want 11", row.Gross)
	}
	if !decimal.RequireFromString(row.Available).Equal(decimal.RequireFromString("10")) ||
		!decimal.RequireFromString(row.Shortage).Equal(decimal.RequireFromString("1")) {
		t.Fatalf("unexpected availability: %+v", row)
	}
}
