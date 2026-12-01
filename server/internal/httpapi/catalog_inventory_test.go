package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestCatalogInventoryAndProcurement(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "stores@sewio.test", "SuperSecret123", "Store Owner", "Store Works")
	token := registered.Data.SessionToken

	// Default units and categories are provisioned.
	resp, body := env.do(t, http.MethodGet, "/api/v1/units", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"code":"KG"`) {
		t.Fatalf("units: %d %s", resp.StatusCode, body)
	}
	var unitsOut struct {
		Data []uom `json:"data"`
	}
	_ = json.Unmarshal(body, &unitsOut)
	unitByName := map[string]string{}
	for _, u := range unitsOut.Data {
		unitByName[u.Code] = u.ID
	}
	kgID := unitByName["KG"]
	pcsID := unitByName["PCS"]

	// Product.
	resp, body = env.do(t, http.MethodPost, "/api/v1/products", token, map[string]any{
		"sku": "TEE-001", "name": "Cotton T-Shirt", "product_type": "goods",
		"base_unit_id": pcsID, "default_sale_rate": "499", "default_tax_rate": "5",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create product: %d %s", resp.StatusCode, body)
	}

	// Material.
	resp, body = env.do(t, http.MethodPost, "/api/v1/materials", token, map[string]any{
		"code": "YRN-40S", "name": "40s Cotton Yarn", "base_unit_id": kgID,
		"tracking_mode": "none", "reorder_level": "100", "reorder_quantity": "100",
		"standard_cost": "50",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create material: %d %s", resp.StatusCode, body)
	}
	var materialOut struct {
		Data material `json:"data"`
	}
	_ = json.Unmarshal(body, &materialOut)
	materialID := materialOut.Data.ID

	// Warehouses.
	warehouseIDs := []string{}
	for _, name := range []string{"Main Store", "Finishing Store", "Receiving"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/warehouses", token, map[string]any{"name": name})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create warehouse: %d %s", resp.StatusCode, body)
		}
		var wh struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &wh)
		warehouseIDs = append(warehouseIDs, wh.Data.ID)
	}

	// Receipt of 100 kg.
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/receipts", token, map[string]any{
		"material_id": materialID, "location_id": warehouseIDs[0], "quantity": "100",
		"unit_id": kgID, "unit_cost": "50",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("receipt: %d %s", resp.StatusCode, body)
	}

	available := func(locationID string) decimal.Decimal {
		resp, body := env.do(t, http.MethodGet, "/api/v1/inventory/balances?material_id="+materialID+"&location_id="+locationID, token, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("balances: %d %s", resp.StatusCode, body)
		}
		var out struct {
			Data []stockBalance `json:"data"`
		}
		_ = json.Unmarshal(body, &out)
		if len(out.Data) == 0 {
			return decimal.Zero
		}
		return decimal.RequireFromString(out.Data[0].Available)
	}
	if got := available(warehouseIDs[0]); !got.Equal(decimal.RequireFromString("100")) {
		t.Fatalf("available after receipt = %s", got)
	}

	// Issue 30.
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/issues", token, map[string]any{
		"material_id": materialID, "location_id": warehouseIDs[0], "quantity": "30",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("issue: %d %s", resp.StatusCode, body)
	}
	if got := available(warehouseIDs[0]); !got.Equal(decimal.RequireFromString("70")) {
		t.Fatalf("available after issue = %s", got)
	}

	// Over-issue rejected.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/inventory/issues", token, map[string]any{
		"material_id": materialID, "location_id": warehouseIDs[0], "quantity": "1000",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("over-issue status = %d, want 422", resp.StatusCode)
	}

	// Transfer 20 to the second warehouse.
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/transfers", token, map[string]any{
		"material_id": materialID, "from_location_id": warehouseIDs[0],
		"to_location_id": warehouseIDs[1], "quantity": "20",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("transfer: %d %s", resp.StatusCode, body)
	}
	if got := available(warehouseIDs[0]); !got.Equal(decimal.RequireFromString("50")) {
		t.Fatalf("source after transfer = %s", got)
	}
	if got := available(warehouseIDs[1]); !got.Equal(decimal.RequireFromString("20")) {
		t.Fatalf("destination after transfer = %s", got)
	}

	// Reservation reduces available but not on-hand.
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/reservations", token, map[string]any{
		"material_id": materialID, "location_id": warehouseIDs[0], "quantity": "10",
		"source_type": "manual",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("reservation: %d %s", resp.StatusCode, body)
	}
	var reservation struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &reservation)
	if got := available(warehouseIDs[0]); !got.Equal(decimal.RequireFromString("40")) {
		t.Fatalf("available after reservation = %s", got)
	}
	resp, _ = env.do(t, http.MethodPost, "/api/v1/inventory/reservations/"+reservation.Data.ID+"/release", token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("release reservation status = %d", resp.StatusCode)
	}
	if got := available(warehouseIDs[0]); !got.Equal(decimal.RequireFromString("50")) {
		t.Fatalf("available after release = %s", got)
	}

	// Negative adjustment.
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/adjustments", token, map[string]any{
		"material_id": materialID, "location_id": warehouseIDs[0], "quantity": "-5",
		"reason_code": "damage",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("adjustment: %d %s", resp.StatusCode, body)
	}
	if got := available(warehouseIDs[0]); !got.Equal(decimal.RequireFromString("45")) {
		t.Fatalf("available after adjustment = %s", got)
	}

	// Ledger contains receipt, issue, transfer, adjustment.
	resp, body = env.do(t, http.MethodGet, "/api/v1/inventory/ledger?material_id="+materialID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"receipt"`) || !strings.Contains(string(body), `"adjustment_decrease"`) {
		t.Fatalf("ledger: %d %s", resp.StatusCode, body)
	}

	// Stock count posts a variance.
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/stock-counts", token, map[string]any{
		"location_id": warehouseIDs[0],
		"lines":       []map[string]string{{"material_id": materialID, "counted_quantity": "40"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("stock count: %d %s", resp.StatusCode, body)
	}
	var countOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &countOut)
	for _, action := range []string{"submit", "approve", "post"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/stock-counts/"+countOut.Data.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("stock count %s: %d %s", action, resp.StatusCode, body)
		}
	}
	if got := available(warehouseIDs[0]); !got.Equal(decimal.RequireFromString("40")) {
		t.Fatalf("available after stock count = %s", got)
	}

	// Low stock (reorder level 50, available 40).
	resp, body = env.do(t, http.MethodGet, "/api/v1/inventory/low-stock", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), materialID) {
		t.Fatalf("low stock: %d %s", resp.StatusCode, body)
	}

	// Supplier and purchase order.
	resp, body = env.do(t, http.MethodPost, "/api/v1/suppliers", token, map[string]any{
		"name": "Yarn Supplier", "gstin": "33AAACS1234A1Z5", "payment_terms_days": 30,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("supplier: %d %s", resp.StatusCode, body)
	}
	var supplierOut struct {
		Data supplier `json:"data"`
	}
	_ = json.Unmarshal(body, &supplierOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-orders", token, map[string]any{
		"supplier_id":   supplierOut.Data.ID,
		"order_date":    time.Now().Format("2006-01-02"),
		"expected_date": time.Now().AddDate(0, 0, 7).Format("2006-01-02"),
		"lines": []map[string]string{{
			"material_id": materialID, "description": "40s yarn", "quantity": "50",
			"unit_id": kgID, "unit_rate": "100", "tax_rate": "18",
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
	if po.Status != "draft" || len(po.Lines) != 1 {
		t.Fatalf("unexpected PO: %+v", po)
	}
	for _, action := range []string{"submit", "approve", "send"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-orders/"+po.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("PO %s: %d %s", action, resp.StatusCode, body)
		}
	}

	// Receive 20 then 30; second receipt completes the PO.
	for _, qty := range []string{"20", "30"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/goods-receipts", token, map[string]any{
			"purchase_order_id": po.ID,
			"received_date":     time.Now().Format("2006-01-02"),
			"lines": []map[string]string{{
				"purchase_order_line_id": po.Lines[0].ID,
				"received_quantity":      qty,
				"accepted_quantity":      qty,
				"location_id":            warehouseIDs[2],
				"unit_cost":              "100",
			}},
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("GRN %s: %d %s", qty, resp.StatusCode, body)
		}
		var grnOut struct {
			Data goodsReceipt `json:"data"`
		}
		_ = json.Unmarshal(body, &grnOut)
		resp, body = env.do(t, http.MethodPost, "/api/v1/goods-receipts/"+grnOut.Data.ID+"/post", token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("post GRN: %d %s", resp.StatusCode, body)
		}
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/purchase-orders/"+po.ID, token, nil)
	if !strings.Contains(string(body), `"status":"received"`) || !strings.Contains(string(body), `"received_quantity":"50.000000"`) {
		t.Fatalf("PO not fully received: %s", body)
	}
	if got := available(warehouseIDs[2]); !got.Equal(decimal.RequireFromString("50")) {
		t.Fatalf("receiving warehouse available = %s", got)
	}

	// Supplier bill and payment allocation.
	resp, body = env.do(t, http.MethodPost, "/api/v1/supplier-bills", token, map[string]any{
		"supplier_id": supplierOut.Data.ID, "purchase_order_id": po.ID, "bill_number": "SUP-INV-1",
		"bill_date": time.Now().Format("2006-01-02"),
		"due_date":  time.Now().AddDate(0, 0, 30).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("supplier bill: %d %s", resp.StatusCode, body)
	}
	var billOut struct {
		Data supplierBill `json:"data"`
	}
	_ = json.Unmarshal(body, &billOut)
	if !decimal.RequireFromString(billOut.Data.GrandTotal).Equal(decimal.RequireFromString("5900")) {
		t.Fatalf("bill total = %s", billOut.Data.GrandTotal)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/supplier-bills/"+billOut.Data.ID+"/approve", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve bill: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/supplier-payments", token, map[string]any{
		"supplier_id": supplierOut.Data.ID, "payment_date": time.Now().Format("2006-01-02"),
		"amount": "3000", "method": "bank_transfer",
		"allocations": []map[string]string{{"bill_id": billOut.Data.ID, "amount": "3000"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("supplier payment: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/supplier-bills", token, nil)
	if !strings.Contains(string(body), `"status":"partially_paid"`) || !strings.Contains(string(body), `"outstanding":"2900.0000"`) {
		t.Fatalf("bill not partially paid: %s", body)
	}

	// Cross-tenant catalogue isolation.
	other := env.register(t, "other-stores@sewio.test", "SuperSecret123", "Other", "Other Works")
	resp, body = env.do(t, http.MethodGet, "/api/v1/materials/"+materialID, other.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-tenant material status = %d, body = %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/products", other.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"data":[]`) {
		t.Fatalf("other tenant products leaked: %d %s", resp.StatusCode, body)
	}
}
