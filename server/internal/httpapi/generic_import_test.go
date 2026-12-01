package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestGenericImports(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "imports@sewio.test", "SuperSecret123", "Imports Owner", "Imports Works")
	token := reg.Data.SessionToken

	// Suppliers.
	resp, body := env.uploadFile(t, "/api/v1/imports/suppliers", token, nil, "suppliers.csv",
		[]byte("name,code,phone,email,gstin,payment_terms_days\nImported Supplier,IMPSUP,+919000000010,supplier@import.test,,30\n"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("supplier import: %d %s", resp.StatusCode, body)
	}
	var jobOut struct {
		Data struct {
			Job importJob `json:"job"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &jobOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/imports/"+jobOut.Data.Job.ID+"/confirm", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm supplier import: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/suppliers?q=Imported", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Imported Supplier") {
		t.Fatalf("suppliers: %d %s", resp.StatusCode, body)
	}

	// Products.
	resp, body = env.uploadFile(t, "/api/v1/imports/products", token, nil, "products.csv",
		[]byte("sku,name,product_type,default_sale_rate,default_tax_rate\nIMP-SKU,Imported Product,goods,250,5\n"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("product import: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &jobOut)
	env.do(t, http.MethodPost, "/api/v1/imports/"+jobOut.Data.Job.ID+"/confirm", token, map[string]any{})
	resp, body = env.do(t, http.MethodGet, "/api/v1/products?q=IMP-SKU", token, nil)
	if !strings.Contains(string(body), "Imported Product") {
		t.Fatalf("products: %s", body)
	}

	// Materials.
	resp, body = env.uploadFile(t, "/api/v1/imports/materials", token, nil, "materials.csv",
		[]byte("code,name,unit_code,tracking_mode,reorder_level,reorder_quantity,standard_cost\nIMP-MAT,Imported Material,KG,none,10,20,12.5\n"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("material import: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &jobOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/imports/"+jobOut.Data.Job.ID+"/confirm", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm material import: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/materials?q=IMP-MAT", token, nil)
	if !strings.Contains(string(body), "Imported Material") {
		t.Fatalf("materials: %s", body)
	}
	var materialOut struct {
		Data []material `json:"data"`
	}
	_ = json.Unmarshal(body, &materialOut)
	materialID := materialOut.Data[0].ID

	resp, body = env.do(t, http.MethodPost, "/api/v1/warehouses", token, map[string]any{"name": "Import Store", "code": "MAIN"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("warehouse: %d %s", resp.StatusCode, body)
	}

	// Opening stock import posts a ledger receipt and balance.
	resp, body = env.uploadFile(t, "/api/v1/imports/opening-stock", token, nil, "opening.csv",
		[]byte("material_code,location_code,quantity,unit_cost,lot_number\nIMP-MAT,MAIN,25,10,\n"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("opening stock import: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &jobOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/imports/"+jobOut.Data.Job.ID+"/confirm", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm opening stock: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/inventory/balances?material_id="+materialID, token, nil)
	if !strings.Contains(string(body), `"on_hand":"25.000000"`) {
		t.Fatalf("balances: %s", body)
	}

	// Transactional imports: orders and draft invoices.
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Import Buyer"})
	var customerOut struct {
		Data customer `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)
	orderCSV := "order_number,customer_code,received_date,promised_delivery_date,description,quantity,unit_rate,tax_rate,priority\n" +
		"IMP-ORD-1," + customerOut.Data.Code + ",2026-11-01,2026-11-20,Imported order line,10,100,5,high\n"
	resp, body = env.uploadFile(t, "/api/v1/imports/orders", token, nil, "orders.csv", []byte(orderCSV))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("order import: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &jobOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/imports/"+jobOut.Data.Job.ID+"/confirm", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm orders: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/orders?limit=100", token, nil)
	if !strings.Contains(string(body), "IMP-ORD-1") {
		t.Fatalf("imported order missing: %s", body)
	}

	invoiceCSV := "invoice_number,customer_code,invoice_date,due_date,description,quantity,unit_rate,tax_rate\n" +
		"IMP-INV-1," + customerOut.Data.Code + ",2026-11-02,2026-12-02,Imported invoice line,5,200,5\n"
	resp, body = env.uploadFile(t, "/api/v1/imports/invoices", token, nil, "invoices.csv", []byte(invoiceCSV))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice import: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &jobOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/imports/"+jobOut.Data.Job.ID+"/confirm", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm invoices: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/invoices?limit=100", token, nil)
	if !strings.Contains(string(body), "IMP-INV-1") {
		t.Fatalf("imported invoice missing: %s", body)
	}
}
