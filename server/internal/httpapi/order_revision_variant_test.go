package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestOrderRevisionAndTimeline(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "revision@sewio.test", "SuperSecret123", "Revision Owner", "Revision Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Revision Buyer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data customer `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
		"customer_id": customerOut.Data.ID, "received_date": time.Now().Format("2006-01-02"),
		"promised_delivery_date": time.Now().AddDate(0, 0, 7).Format("2006-01-02"),
		"lines":                  []map[string]string{{"description": "Original line", "quantity": "10", "unit_rate": "100", "tax_rate": "0"}},
		"specification":          map[string]any{"fabric": "cotton", "gsm": 180},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("order: %d %s", resp.StatusCode, body)
	}
	var orderOut struct {
		Data salesOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &orderOut)
	orderID := orderOut.Data.ID
	if orderOut.Data.Revision != 1 {
		t.Fatalf("initial revision = %d", orderOut.Data.Revision)
	}
	var specification map[string]any
	_ = json.Unmarshal(orderOut.Data.Specification, &specification)
	if specification["fabric"] != "cotton" {
		t.Fatalf("specification snapshot = %s", orderOut.Data.Specification)
	}
	// Link a work order to prove the impact calculation.
	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders", token, map[string]any{
		"description": "Revision production", "target_quantity": "10", "sales_order_id": orderID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("work order: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/orders/"+orderID+"/revise", token, map[string]any{
		"reason": "",
		"lines":  []map[string]string{{"description": "Revised", "quantity": "12", "unit_rate": "110", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("reason required: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders/"+orderID+"/revise", token, map[string]any{
		"reason":        "Customer increased quantity",
		"specification": map[string]any{"fabric": "cotton", "gsm": 200},
		"lines":         []map[string]string{{"description": "Revised line", "quantity": "12", "unit_rate": "110", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revise: %d %s", resp.StatusCode, body)
	}
	var revised struct {
		Data salesOrder `json:"data"`
		Meta struct {
			Revision int            `json:"revision"`
			Impact   map[string]int `json:"impact"`
		} `json:"meta"`
	}
	_ = json.Unmarshal(body, &revised)
	if revised.Data.Revision != 2 || revised.Meta.Revision != 2 ||
		!decimal.RequireFromString(revised.Data.GrandTotal).Equal(decimal.RequireFromString("1320")) {
		t.Fatalf("revised order: %+v meta=%+v", revised.Data, revised.Meta)
	}
	if revised.Meta.Impact["work_orders"] != 1 {
		t.Fatalf("impact = %+v", revised.Meta.Impact)
	}
	_ = json.Unmarshal(revised.Data.Specification, &specification)
	if specification["gsm"] != float64(200) {
		t.Fatalf("revised specification = %s", revised.Data.Specification)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/orders/"+orderID+"/revisions", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Customer increased quantity") ||
		!strings.Contains(string(body), `"revision":1`) ||
		!strings.Contains(string(body), `"gsm":180`) || !strings.Contains(string(body), `"gsm":200`) {
		t.Fatalf("revisions: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/orders/"+orderID+"/timeline", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "order.revised") ||
		!strings.Contains(string(body), "order.created") {
		t.Fatalf("timeline: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/orders/"+orderID+"/cancel", token, map[string]any{"reason": "done"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cancel: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders/"+orderID+"/revise", token, map[string]any{
		"reason": "too late", "lines": []map[string]string{{"description": "X", "quantity": "1", "unit_rate": "1", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("cancelled revision: %d %s", resp.StatusCode, body)
	}
}

func TestProductVariantMatrix(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "variants@sewio.test", "SuperSecret123", "Variant Owner", "Variant Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodGet, "/api/v1/units", token, nil)
	var unitsOut struct {
		Data []struct {
			ID   string `json:"id"`
			Code string `json:"code"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &unitsOut)
	pcsID := ""
	for _, unit := range unitsOut.Data {
		if unit.Code == "PCS" {
			pcsID = unit.ID
		}
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/products", token, map[string]any{
		"sku": "VAR-TEE", "name": "Variant T-Shirt", "product_type": "goods",
		"base_unit_id": pcsID, "default_sale_rate": "499", "default_tax_rate": "5",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("product: %d %s", resp.StatusCode, body)
	}
	var productOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &productOut)
	productID := productOut.Data.ID

	resp, body = env.do(t, http.MethodPost, "/api/v1/products/"+productID+"/variants", token, map[string]any{
		"variant_code": "VAR-TEE-M-RED", "size": "M", "color": "Red",
		"attributes": map[string]any{"gsm": 180}, "barcode": "8901234567890",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("variant: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/products/"+productID+"/variants", token, map[string]any{
		"variant_code": "VAR-TEE-M-RED-2", "size": "M", "color": "Red",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "DUPLICATE_COMBINATION") {
		t.Fatalf("duplicate combination: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/products/"+productID+"/variants", token, map[string]any{
		"variant_code": "VAR-TEE-L-BLUE", "size": "L", "color": "Blue",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("second variant: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/products/"+productID+"/variants", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "VAR-TEE-M-RED") ||
		!strings.Contains(string(body), `"gsm":180`) {
		t.Fatalf("variants: %d %s", resp.StatusCode, body)
	}
	var variantsOut struct {
		Data []productVariant `json:"data"`
	}
	_ = json.Unmarshal(body, &variantsOut)
	if len(variantsOut.Data) != 2 {
		t.Fatalf("variant count = %d", len(variantsOut.Data))
	}
	var firstID string
	for _, variant := range variantsOut.Data {
		if variant.VariantCode == "VAR-TEE-M-RED" {
			firstID = variant.ID
		}
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/variants/"+firstID, token, map[string]any{
		"size": "M", "color": "Red", "status": "inactive",
		"attributes": map[string]any{"gsm": 180, "fit": "regular"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update variant: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/variants/"+firstID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete variant: %d %s", resp.StatusCode, body)
	}
}
