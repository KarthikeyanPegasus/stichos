package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPurchaseRequisitionConversion(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "requisition@sewio.test", "SuperSecret123", "Req Owner", "Req Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodGet, "/api/v1/units", token, nil)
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
		"code": "REQ-MAT", "name": "Requisition Material", "base_unit_id": kgID, "tracking_mode": "none",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("material: %d %s", resp.StatusCode, body)
	}
	var materialOut struct {
		Data material `json:"data"`
	}
	_ = json.Unmarshal(body, &materialOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/suppliers", token, map[string]any{"name": "Req Supplier"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("supplier: %d %s", resp.StatusCode, body)
	}
	var supplierOut struct {
		Data supplier `json:"data"`
	}
	_ = json.Unmarshal(body, &supplierOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-requisitions", token, map[string]any{
		"requested_by": "Store keeper", "department": "Production", "required_date": "2026-12-15",
		"lines": []map[string]string{{
			"material_id": materialOut.Data.ID, "quantity": "25", "unit_id": kgID, "estimated_unit_rate": "40",
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("requisition: %d %s", resp.StatusCode, body)
	}
	var reqOut struct {
		Data purchaseRequisition `json:"data"`
	}
	_ = json.Unmarshal(body, &reqOut)
	req := reqOut.Data
	if req.Status != "draft" || len(req.Lines) != 1 || req.Lines[0].Description != "Requisition Material" {
		t.Fatalf("requisition: %+v", req)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-requisitions/"+req.ID+"/convert", token, map[string]any{
		"supplier_id": supplierOut.Data.ID,
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("draft conversion status = %d, want 422: %s", resp.StatusCode, body)
	}
	for _, action := range []string{"submit", "approve"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-requisitions/"+req.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", action, resp.StatusCode, body)
		}
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-requisitions/"+req.ID+"/convert", token, map[string]any{
		"supplier_id": supplierOut.Data.ID,
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"status":"draft"`) {
		t.Fatalf("convert: %d %s", resp.StatusCode, body)
	}
	var converted struct {
		Data struct {
			PurchaseOrderID string `json:"purchase_order_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &converted)
	resp, body = env.do(t, http.MethodGet, "/api/v1/purchase-orders/"+converted.Data.PurchaseOrderID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Requisition Material") ||
		!strings.Contains(string(body), `"grand_total":"1000.0000"`) {
		t.Fatalf("purchase order: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/purchase-requisitions/"+req.ID, token, nil)
	if !strings.Contains(string(body), `"status":"converted"`) {
		t.Fatalf("requisition status: %s", body)
	}
}
