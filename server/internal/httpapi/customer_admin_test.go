package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestCustomerMergeArchiveStatementAndPricing(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "crmadmin@sewio.test", "SuperSecret123", "CRM Owner", "CRM Works")
	token := reg.Data.SessionToken

	newCustomer := func(name string) customer {
		resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": name})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("customer %s: %d %s", name, resp.StatusCode, body)
		}
		var out struct {
			Data customer `json:"data"`
		}
		_ = json.Unmarshal(body, &out)
		return out.Data
	}
	source := newCustomer("Merge Source")
	target := newCustomer("Merge Target")

	// Attach an order to the source customer.
	resp, body := env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
		"customer_id": source.ID, "received_date": time.Now().Format("2006-01-02"),
		"promised_delivery_date": time.Now().AddDate(0, 0, 7).Format("2006-01-02"),
		"lines":                  []map[string]string{{"description": "Merge order", "quantity": "1", "unit_rate": "100"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("order: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers/"+target.ID+"/merge", token, map[string]any{
		"source_customer_id": source.ID, "reason": "Duplicate record",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"merged"`) {
		t.Fatalf("merge: %d %s", resp.StatusCode, body)
	}
	var mergedInto *string
	if err := env.pool.QueryRow(context.Background(), `SELECT merged_into_customer_id::text FROM customers WHERE id=$1`,
		source.ID).Scan(&mergedInto); err != nil || mergedInto == nil || *mergedInto != target.ID {
		t.Fatalf("source customer not merged: %v %v", mergedInto, err)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/orders?customer_id="+target.ID+"&limit=100", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"customer_id":"`+target.ID+`"`) {
		t.Fatalf("moved order: %d %s", resp.StatusCode, body)
	}

	// Archive guards against open receivables, then archives a clean customer.
	busy := newCustomer("Busy Customer")
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": busy.ID, "invoice_date": time.Now().Format("2006-01-02"),
		"due_date": time.Now().AddDate(0, 0, 30).Format("2006-01-02"),
		"lines":    []map[string]string{{"description": "Open invoice", "quantity": "1", "unit_rate": "100", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("busy invoice: %d %s", resp.StatusCode, body)
	}
	var busyInvoice struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &busyInvoice)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+busyInvoice.Data.ID+"/issue", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue busy invoice: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers/"+busy.ID+"/archive", token, map[string]any{"reason": "Inactive"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "HAS_OPEN_ACTIVITY") {
		t.Fatalf("archive busy: %d %s", resp.StatusCode, body)
	}

	clean := newCustomer("Clean Customer")
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers/"+clean.ID+"/archive", token, map[string]any{"reason": "No longer trading"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("archive: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers/"+clean.ID+"/unarchive", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unarchive: %d %s", resp.StatusCode, body)
	}

	// Statement: invoice 118, receipt 50, closing 68.
	stmtCustomer := newCustomer("Statement Customer")
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": stmtCustomer.ID, "invoice_date": time.Now().Format("2006-01-02"),
		"due_date": time.Now().AddDate(0, 0, 30).Format("2006-01-02"),
		"lines":    []map[string]string{{"description": "Statement line", "quantity": "1", "unit_rate": "100", "tax_rate": "18"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("statement invoice: %d %s", resp.StatusCode, body)
	}
	var stmtInvoice struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &stmtInvoice)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+stmtInvoice.Data.ID+"/issue", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue statement invoice: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customer-receipts", token, map[string]any{
		"customer_id": stmtCustomer.ID, "receipt_date": time.Now().Format("2006-01-02"),
		"amount": "50", "method": "upi",
		"allocations": []map[string]string{{"invoice_id": stmtInvoice.Data.ID, "amount": "50"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("receipt: %d %s", resp.StatusCode, body)
	}
	from := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	resp, body = env.do(t, http.MethodGet, "/api/v1/customers/"+stmtCustomer.ID+"/statement?from="+from, token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("statement: %d %s", resp.StatusCode, body)
	}
	var stmt struct {
		Data customerStatement `json:"data"`
	}
	_ = json.Unmarshal(body, &stmt)
	if !decimal.RequireFromString(stmt.Data.ClosingBalance).Equal(decimal.RequireFromString("68")) ||
		len(stmt.Data.Entries) != 2 || !decimal.RequireFromString(stmt.Data.TotalReceived).Equal(decimal.RequireFromString("50")) {
		t.Fatalf("statement: %+v", stmt.Data)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/customers/"+stmtCustomer.ID+"/statement/pdf?from="+from, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("statement pdf: %d %q", resp.StatusCode, body[:min(8, len(body))])
	}

	// Customer-specific price CRUD.
	resp, body = env.do(t, http.MethodGet, "/api/v1/units", token, nil)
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
		"sku": "CRM-PRICE", "name": "Priced Product", "product_type": "goods",
		"base_unit_id": pcsID, "default_sale_rate": "200", "default_tax_rate": "5",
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
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers/"+stmtCustomer.ID+"/prices", token, map[string]any{
		"product_id": productOut.Data.ID, "price": "175", "min_quantity": "10",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create price: %d %s", resp.StatusCode, body)
	}
	var priceOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &priceOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/customers/"+stmtCustomer.ID+"/prices", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"price":"175.0000"`) ||
		!strings.Contains(string(body), "CRM-PRICE") {
		t.Fatalf("list prices: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/customers/"+stmtCustomer.ID+"/prices/"+priceOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete price: %d %s", resp.StatusCode, body)
	}
}
