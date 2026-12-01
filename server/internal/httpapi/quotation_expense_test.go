package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestQuotationsExpensesAndAging(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "quotes@sewio.test", "SuperSecret123", "Quote Owner", "Quote Works")
	token := registered.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Quote Buyer", "gstin": "33AAACS1234A1Z5",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data customer `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)
	customerID := customerOut.Data.ID

	resp, body = env.do(t, http.MethodPost, "/api/v1/quotations", token, map[string]any{
		"customer_id": customerID,
		"quote_date":  time.Now().Format("2006-01-02"),
		"valid_until": time.Now().AddDate(0, 0, 14).Format("2006-01-02"),
		"lines": []map[string]string{{
			"description": "Quotation service", "quantity": "10", "unit": "kg",
			"unit_rate": "100", "tax_rate": "18",
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create quotation: %d %s", resp.StatusCode, body)
	}
	var quoteOut struct {
		Data quotation `json:"data"`
	}
	if err := json.Unmarshal(body, &quoteOut); err != nil {
		t.Fatalf("decode quotation: %v", err)
	}
	quote := quoteOut.Data
	if quote.QuoteNumber != "QUO-00001" || quote.Status != "draft" {
		t.Fatalf("unexpected quotation: %+v", quote)
	}
	if !decimal.RequireFromString(quote.GrandTotal).Equal(decimal.RequireFromString("1180")) {
		t.Fatalf("quotation total = %s", quote.GrandTotal)
	}

	// Send then accept.
	resp, body = env.do(t, http.MethodPost, "/api/v1/quotations/"+quote.ID+"/send", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"sent"`) {
		t.Fatalf("send quote: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/quotations/"+quote.ID+"/accept", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"accepted"`) {
		t.Fatalf("accept quote: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/quotations/"+quote.ID+"/pdf", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("quotation PDF: %d %s", resp.StatusCode, body)
	}

	// Convert to an order.
	resp, body = env.do(t, http.MethodPost, "/api/v1/quotations/"+quote.ID+"/convert", token, map[string]any{
		"received_date":          time.Now().Format("2006-01-02"),
		"promised_delivery_date": time.Now().AddDate(0, 0, 10).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("convert quote: %d %s", resp.StatusCode, body)
	}
	var orderOut struct {
		Data salesOrder `json:"data"`
	}
	if err := json.Unmarshal(body, &orderOut); err != nil {
		t.Fatalf("decode converted order: %v", err)
	}
	if orderOut.Data.OrderNumber != "ORD-00001" || orderOut.Data.CustomerID != customerID {
		t.Fatalf("unexpected converted order: %+v", orderOut.Data)
	}
	// Idempotent conversion returns the same order.
	resp, body = env.do(t, http.MethodPost, "/api/v1/quotations/"+quote.ID+"/convert", token, map[string]any{
		"received_date":          time.Now().Format("2006-01-02"),
		"promised_delivery_date": time.Now().AddDate(0, 0, 10).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), orderOut.Data.ID) {
		t.Fatalf("repeat conversion: %d %s", resp.StatusCode, body)
	}

	// Expense lifecycle.
	resp, body = env.do(t, http.MethodPost, "/api/v1/expenses", token, map[string]any{
		"expense_date":   time.Now().Format("2006-01-02"),
		"category":       "Transport",
		"vendor":         "Fast Movers",
		"description":    "Delivery to buyer",
		"amount":         "500",
		"tax_amount":     "90",
		"payment_method": "upi",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create expense: %d %s", resp.StatusCode, body)
	}
	var expenseOut struct {
		Data expense `json:"data"`
	}
	if err := json.Unmarshal(body, &expenseOut); err != nil {
		t.Fatalf("decode expense: %v", err)
	}
	exp := expenseOut.Data
	if exp.ExpenseNumber != "EXP-00001" || exp.Status != "submitted" ||
		!decimal.RequireFromString(exp.Total).Equal(decimal.RequireFromString("590")) {
		t.Fatalf("unexpected expense: %+v", exp)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/expenses/"+exp.ID+"/approve", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"approved"`) {
		t.Fatalf("approve expense: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/expenses/"+exp.ID+"/post", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"posted"`) {
		t.Fatalf("post expense: %d %s", resp.StatusCode, body)
	}

	// Invoice and receivables ageing.
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerID, "order_id": orderOut.Data.ID,
		"invoice_date": time.Now().Format("2006-01-02"),
		"due_date":     time.Now().AddDate(0, 0, 30).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	if err := json.Unmarshal(body, &invoiceOut); err != nil {
		t.Fatalf("decode invoice: %v", err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue invoice: %d %s", resp.StatusCode, body)
	}

	// An overdue manual invoice should fall into the 31-60 day bucket.
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id":  customerID,
		"invoice_date": time.Now().AddDate(0, 0, -60).Format("2006-01-02"),
		"due_date":     time.Now().AddDate(0, 0, -45).Format("2006-01-02"),
		"lines":        []map[string]string{{"description": "Overdue service", "quantity": "1", "unit_rate": "100", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("overdue invoice: %d %s", resp.StatusCode, body)
	}
	var overdueOut struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &overdueOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+overdueOut.Data.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue overdue invoice: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/finance/receivables-aging", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("aging: %d %s", resp.StatusCode, body)
	}
	var aging struct {
		Data struct {
			Buckets struct {
				Current    string `json:"current"`
				Days31To60 string `json:"days_31_60"`
				Total      string `json:"total"`
			} `json:"buckets"`
			Customers []agingRow `json:"customers"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &aging); err != nil {
		t.Fatalf("decode aging: %v", err)
	}
	if !decimal.RequireFromString(aging.Data.Buckets.Total).Equal(decimal.RequireFromString("1280")) ||
		!decimal.RequireFromString(aging.Data.Buckets.Current).Equal(decimal.RequireFromString("1180")) ||
		!decimal.RequireFromString(aging.Data.Buckets.Days31To60).Equal(decimal.RequireFromString("100")) {
		t.Fatalf("unexpected aging buckets: %+v", aging.Data.Buckets)
	}
	if len(aging.Data.Customers) != 1 || aging.Data.Customers[0].CustomerID != customerID {
		t.Fatalf("unexpected aging customers: %+v", aging.Data.Customers)
	}

	// Cross-tenant quotation/expense isolation.
	other := env.register(t, "other-quotes@sewio.test", "SuperSecret123", "Other", "Other Works")
	resp, _ = env.do(t, http.MethodGet, "/api/v1/quotations/"+quote.ID, other.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-tenant quotation status = %d, want 404", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/expenses", other.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("other tenant expenses status = %d", resp.StatusCode)
	}
}
