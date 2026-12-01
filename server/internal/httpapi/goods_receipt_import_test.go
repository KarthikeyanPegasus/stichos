package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGoodsReceiptImport(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "grnimport@sewio.test", "SuperSecret123", "GRN Owner", "GRN Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodGet, "/api/v1/units", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("units: %d %s", resp.StatusCode, body)
	}
	var unitsOut struct {
		Data []struct {
			ID   string `json:"id"`
			Code string `json:"code"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &unitsOut)
	kgID := ""
	for _, unit := range unitsOut.Data {
		if unit.Code == "KG" {
			kgID = unit.ID
		}
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/materials", token, map[string]any{
		"code": "GRN-MAT", "name": "GRN Material", "base_unit_id": kgID, "tracking_mode": "none",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("material: %d %s", resp.StatusCode, body)
	}
	var materialOut struct {
		Data material `json:"data"`
	}
	_ = json.Unmarshal(body, &materialOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/suppliers", token, map[string]any{"name": "GRN Supplier"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("supplier: %d %s", resp.StatusCode, body)
	}
	var supplierOut struct {
		Data supplier `json:"data"`
	}
	_ = json.Unmarshal(body, &supplierOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/warehouses", token, map[string]any{"name": "GRN Store", "code": "GRNST"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("warehouse: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-orders", token, map[string]any{
		"supplier_id":   supplierOut.Data.ID,
		"order_date":    time.Now().Format("2006-01-02"),
		"expected_date": time.Now().AddDate(0, 0, 7).Format("2006-01-02"),
		"lines": []map[string]string{{
			"material_id": materialOut.Data.ID, "description": "GRN line", "quantity": "40",
			"unit_id": kgID, "unit_rate": "75", "tax_rate": "0",
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("purchase order: %d %s", resp.StatusCode, body)
	}
	var poOut struct {
		Data purchaseOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &poOut)
	po := poOut.Data
	for _, action := range []string{"submit", "approve", "send"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-orders/"+po.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("PO %s: %d %s", action, resp.StatusCode, body)
		}
	}

	csvData := "po_number,material_code,location_code,received_date,received_quantity,accepted_quantity,unit_cost,lot_number\n" +
		po.PONumber + ",GRN-MAT,GRNST," + time.Now().Format("2006-01-02") + ",15,15,75,\n"
	resp, body = env.uploadFile(t, "/api/v1/imports/goods-receipts", token, nil, "grns.csv", []byte(csvData))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("goods receipt import: %d %s", resp.StatusCode, body)
	}
	var jobOut struct {
		Data struct {
			Job importJob `json:"job"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &jobOut)
	if jobOut.Data.Job.ValidRows != 1 {
		t.Fatalf("job: %+v", jobOut.Data.Job)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/imports/"+jobOut.Data.Job.ID+"/confirm", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm goods receipts: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/purchase-orders/"+po.ID, token, nil)
	if !strings.Contains(string(body), `"status":"partially_received"`) ||
		!strings.Contains(string(body), `"received_quantity":"15.000000"`) {
		t.Fatalf("PO after import: %s", body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/inventory/balances?material_id="+materialOut.Data.ID, token, nil)
	if !strings.Contains(string(body), `"on_hand":"15.000000"`) {
		t.Fatalf("balance after import: %s", body)
	}
}
