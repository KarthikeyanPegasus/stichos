package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSupplierDuplicateDetectionAndHistory(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "supplierhistory@sewio.test", "SuperSecret123", "Supplier Owner", "Supplier Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/suppliers", token, map[string]any{
		"name": "Precision Yarns", "phone": "+91 90000 00001", "gstin": "33AAACS1234A1Z5",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("supplier: %d %s", resp.StatusCode, body)
	}
	var supplierOut struct {
		Data supplier `json:"data"`
	}
	_ = json.Unmarshal(body, &supplierOut)
	supplierID := supplierOut.Data.ID
	resp, body = env.do(t, http.MethodPost, "/api/v1/suppliers", token, map[string]any{
		"name": "  precision   yarns ", "phone": "919000000001",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("duplicate supplier: %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), `"warnings"`) || !strings.Contains(string(body), supplierID) {
		t.Fatalf("duplicate warning: %s", body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/units", token, nil)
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
		"code": "SUP-HIST-MAT", "name": "History Yarn", "base_unit_id": kgID, "tracking_mode": "none",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("material: %d %s", resp.StatusCode, body)
	}
	var materialOut struct {
		Data material `json:"data"`
	}
	_ = json.Unmarshal(body, &materialOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/warehouses", token, map[string]any{"name": "History Store", "code": "HIST"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("warehouse: %d %s", resp.StatusCode, body)
	}
	var warehouseOut struct {
		Data warehouse `json:"data"`
	}
	_ = json.Unmarshal(body, &warehouseOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-orders", token, map[string]any{
		"supplier_id": supplierID, "order_date": time.Now().AddDate(0, 0, -5).Format("2006-01-02"),
		"expected_date": time.Now().Format("2006-01-02"),
		"lines": []map[string]string{{"material_id": materialOut.Data.ID, "description": "History line",
			"quantity": "10", "unit_id": kgID, "unit_rate": "75", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("purchase order: %d %s", resp.StatusCode, body)
	}
	var poOut struct {
		Data purchaseOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &poOut)
	for _, action := range []string{"submit", "approve", "send"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-orders/"+poOut.Data.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("PO %s: %d %s", action, resp.StatusCode, body)
		}
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/goods-receipts", token, map[string]any{
		"purchase_order_id": poOut.Data.ID, "received_date": time.Now().Format("2006-01-02"),
		"lines": []map[string]string{{"purchase_order_line_id": poOut.Data.Lines[0].ID,
			"received_quantity": "5", "accepted_quantity": "5", "location_id": warehouseOut.Data.ID, "unit_cost": "75"}},
	})
	if resp.StatusCode == http.StatusCreated {
		var grnOut struct {
			Data goodsReceipt `json:"data"`
		}
		_ = json.Unmarshal(body, &grnOut)
		env.do(t, http.MethodPost, "/api/v1/goods-receipts/"+grnOut.Data.ID+"/post", token, map[string]any{})
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/supplier-bills", token, map[string]any{
		"supplier_id": supplierID, "purchase_order_id": poOut.Data.ID, "bill_number": "SUP-HIST-1",
		"bill_date": time.Now().Format("2006-01-02"),
		"due_date":  time.Now().AddDate(0, 0, 30).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("supplier bill: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/suppliers/"+supplierID+"/history", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("supplier history: %d %s", resp.StatusCode, body)
	}
	var history struct {
		Data struct {
			Summary struct {
				PurchaseOrders int    `json:"purchase_orders"`
				Bills          int    `json:"bills"`
				Billed         string `json:"billed"`
				PurchaseValue  string `json:"purchase_value"`
			} `json:"summary"`
			PriceHistory []struct {
				MaterialCode string `json:"material_code"`
				UnitRate     string `json:"unit_rate"`
			} `json:"price_history"`
			RecentOrders []struct {
				PONumber string `json:"po_number"`
			} `json:"recent_orders"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &history)
	if history.Data.Summary.PurchaseOrders != 1 || history.Data.Summary.Bills != 1 ||
		history.Data.Summary.PurchaseValue != "750.00" || history.Data.Summary.Billed != "750.00" {
		t.Fatalf("summary: %+v", history.Data.Summary)
	}
	if len(history.Data.PriceHistory) != 1 || history.Data.PriceHistory[0].MaterialCode != "SUP-HIST-MAT" ||
		history.Data.PriceHistory[0].UnitRate != "75.0000" {
		t.Fatalf("price history: %+v", history.Data.PriceHistory)
	}
	if len(history.Data.RecentOrders) != 1 || history.Data.RecentOrders[0].PONumber != poOut.Data.PONumber {
		t.Fatalf("recent orders: %+v", history.Data.RecentOrders)
	}
}
