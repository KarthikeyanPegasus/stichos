package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestOrdersCalendarDeliveriesAndBilling(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "sales@sewio.test", "SuperSecret123", "Sales Owner", "Sales Works")
	token := registered.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Calendar Buyer", "gstin": "33AAACS1234A1Z5",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data customer `json:"data"`
	}
	if err := json.Unmarshal(body, &customerOut); err != nil {
		t.Fatalf("decode customer: %v", err)
	}
	customerID := customerOut.Data.ID

	received := time.Now().AddDate(0, 0, -2).Format("2006-01-02")
	promised := time.Now().AddDate(0, 0, 7).Format("2006-01-02")

	resp, body = env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
		"customer_id":            customerID,
		"received_date":          received,
		"promised_delivery_date": promised,
		"priority":               "high",
		"customer_po_number":     "BUYER-PO-77",
		"delivery_address":       "Plot 14, SIDCO, Tiruppur",
		"shipping_terms":         "Ex-works Tiruppur",
		"lines": []map[string]string{{
			"description": "40s winding cone service", "quantity": "100", "unit": "kg",
			"unit_rate": "12.00", "tax_rate": "5",
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create order: %d %s", resp.StatusCode, body)
	}
	var orderOut struct {
		Data salesOrder `json:"data"`
	}
	if err := json.Unmarshal(body, &orderOut); err != nil {
		t.Fatalf("decode order: %v", err)
	}
	order := orderOut.Data
	if order.OrderNumber != "ORD-00001" || order.Status != "confirmed" {
		t.Fatalf("unexpected order: %+v", order)
	}
	if !decimal.RequireFromString(order.Subtotal).Equal(decimal.RequireFromString("1200")) ||
		!decimal.RequireFromString(order.GrandTotal).Equal(decimal.RequireFromString("1260")) {
		t.Fatalf("unexpected order totals: %+v", order)
	}
	if len(order.Lines) != 1 {
		t.Fatalf("order lines = %d, want 1", len(order.Lines))
	}
	if order.CustomerPONumber == nil || *order.CustomerPONumber != "BUYER-PO-77" ||
		order.DeliveryAddress == nil || *order.DeliveryAddress != "Plot 14, SIDCO, Tiruppur" {
		t.Fatalf("order references not saved: %+v", order)
	}

	// A duplicate customer PO and an overlapping line produce warnings but do not block.
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
		"customer_id":            customerID,
		"received_date":          received,
		"promised_delivery_date": promised,
		"customer_po_number":     "BUYER-PO-77",
		"lines": []map[string]string{{
			"description": "40s winding cone service", "quantity": "100", "unit": "kg",
			"unit_rate": "12.00", "tax_rate": "5",
		}},
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), "BUYER-PO-77") {
		t.Fatalf("duplicate warning: %d %s", resp.StatusCode, body)
	}

	// Date validation.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
		"customer_id":            customerID,
		"received_date":          promised,
		"promised_delivery_date": received,
		"lines": []map[string]string{{
			"description": "Bad dates", "quantity": "1", "unit_rate": "1",
		}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("promised-before-received status = %d, want 422", resp.StatusCode)
	}

	// Calendar projection.
	resp, body = env.do(t, http.MethodGet,
		"/api/v1/calendar/events?from="+received+"&to="+promised, token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("calendar: %d %s", resp.StatusCode, body)
	}
	var eventsOut struct {
		Data []calendarEvent `json:"data"`
	}
	if err := json.Unmarshal(body, &eventsOut); err != nil {
		t.Fatalf("decode calendar: %v", err)
	}
	types := map[string]bool{}
	for _, e := range eventsOut.Data {
		types[e.Type] = true
	}
	if !types["order_received"] || !types["delivery_due"] {
		t.Fatalf("calendar event types = %v", types)
	}

	// Reschedule the promised date.
	newPromised := time.Now().AddDate(0, 0, 12).Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders/"+order.ID+"/reschedule", token, map[string]any{
		"promised_delivery_date": newPromised, "reason": "Customer request",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), newPromised) {
		t.Fatalf("reschedule: %d %s", resp.StatusCode, body)
	}

	lineID := order.Lines[0].ID
	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries", token, map[string]any{
		"order_id": order.ID, "delivery_date": newPromised,
		"lines": []map[string]string{{"order_line_id": lineID, "quantity": "101"}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("over-delivery status = %d, body = %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries", token, map[string]any{
		"order_id": order.ID, "delivery_date": newPromised, "carrier": "BlueDart",
		"lines": []map[string]string{{"order_line_id": lineID, "quantity": "40"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create delivery: %d %s", resp.StatusCode, body)
	}
	var deliveryOut struct {
		Data delivery `json:"data"`
	}
	if err := json.Unmarshal(body, &deliveryOut); err != nil {
		t.Fatalf("decode delivery: %v", err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries/"+deliveryOut.Data.ID+"/deliver", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"delivered"`) {
		t.Fatalf("deliver: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/orders/"+order.ID, token, nil)
	if !strings.Contains(string(body), `"status":"partially_delivered"`) {
		t.Fatalf("order should be partially delivered: %s", body)
	}

	// Remaining delivery completes the order.
	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries", token, map[string]any{
		"order_id": order.ID, "delivery_date": newPromised,
		"lines": []map[string]string{{"order_line_id": lineID, "quantity": "60"}},
	})
	var secondDelivery struct {
		Data delivery `json:"data"`
	}
	_ = json.Unmarshal(body, &secondDelivery)
	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries/"+secondDelivery.Data.ID+"/deliver", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("deliver remainder: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/orders/"+order.ID, token, nil)
	if !strings.Contains(string(body), `"status":"delivered"`) {
		t.Fatalf("order should be delivered: %s", body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/deliveries/"+deliveryOut.Data.ID+"/challan", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("delivery challan PDF: %d %s", resp.StatusCode, body)
	}

	// Invoice copied from the order.
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerID, "order_id": order.ID,
		"invoice_date": time.Now().Format("2006-01-02"),
		"due_date":     time.Now().AddDate(0, 0, 30).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	if err := json.Unmarshal(body, &invoiceOut); err != nil {
		t.Fatalf("decode invoice: %v", err)
	}
	inv := invoiceOut.Data
	if inv.Status != "draft" || len(inv.Lines) != 1 || inv.InvoiceNumber != "INV-00001" {
		t.Fatalf("unexpected invoice: %+v", inv)
	}
	if inv.AmountInWords != "Rupees One Thousand Two Hundred Sixty Only" {
		t.Fatalf("amount in words = %q", inv.AmountInWords)
	}
	resp, _ = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerID, "order_id": order.ID,
		"invoice_date": time.Now().Format("2006-01-02"),
		"due_date":     time.Now().AddDate(0, 0, 30).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate invoice status = %d, want 409", resp.StatusCode)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+inv.ID+"/issue", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"issued"`) {
		t.Fatalf("issue invoice: %d %s", resp.StatusCode, body)
	}

	// Partial payment then full settlement.
	resp, body = env.do(t, http.MethodPost, "/api/v1/customer-receipts", token, map[string]any{
		"customer_id": customerID, "receipt_date": time.Now().Format("2006-01-02"),
		"amount": "500", "method": "upi", "reference": "UPI-1",
		"allocations": []map[string]string{{"invoice_id": inv.ID, "amount": "500"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("partial receipt: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/invoices/"+inv.ID+"/pdf", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("invoice PDF: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/invoices/"+inv.ID, token, nil)
	var partial struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &partial)
	if partial.Data.Status != "partially_paid" || !decimal.RequireFromString(partial.Data.Outstanding).Equal(decimal.RequireFromString("760")) {
		t.Fatalf("unexpected partial invoice: %+v", partial.Data)
	}

	resp, _ = env.do(t, http.MethodPost, "/api/v1/customer-receipts", token, map[string]any{
		"customer_id": customerID, "receipt_date": time.Now().Format("2006-01-02"),
		"amount": "800", "method": "bank_transfer",
		"allocations": []map[string]string{{"invoice_id": inv.ID, "amount": "800"}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("over-allocation status = %d, want 422", resp.StatusCode)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/customer-receipts", token, map[string]any{
		"customer_id": customerID, "receipt_date": time.Now().Format("2006-01-02"),
		"amount": "760", "method": "bank_transfer",
		"allocations": []map[string]string{{"invoice_id": inv.ID, "amount": "760"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("full receipt: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/invoices/"+inv.ID, token, nil)
	if !strings.Contains(string(body), `"status":"paid"`) {
		t.Fatalf("invoice should be paid: %s", body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/dashboard/summary", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"customers":1`) {
		t.Fatalf("dashboard summary: %d %s", resp.StatusCode, body)
	}
	var dashboardOut struct {
		Data struct {
			PipelineValue string `json:"pipeline_value"`
			SalesByDay    []struct {
				Date     string `json:"date"`
				NetSales string `json:"net_sales"`
				Invoices int    `json:"invoices"`
			} `json:"sales_by_day"`
			SalesByStatus []struct {
				Status string `json:"status"`
				Value  string `json:"value"`
			} `json:"sales_by_status"`
			Insights struct {
				CollectionRatePercent float64 `json:"collection_rate_percent"`
				TopCustomers          []struct {
					Name    string `json:"name"`
					Revenue string `json:"revenue"`
				} `json:"top_customers"`
				ReceivablesAging []struct {
					Bucket string `json:"bucket"`
					Amount string `json:"amount"`
				} `json:"receivables_aging"`
			} `json:"insights"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &dashboardOut); err != nil {
		t.Fatalf("decode dashboard: %v", err)
	}
	if len(dashboardOut.Data.SalesByDay) != 7 {
		t.Fatalf("sales_by_day = %d, want 7", len(dashboardOut.Data.SalesByDay))
	}
	if len(dashboardOut.Data.SalesByStatus) == 0 {
		t.Fatalf("sales_by_status is empty")
	}
	if len(dashboardOut.Data.Insights.TopCustomers) != 1 {
		t.Fatalf("insights.top_customers = %d, want 1", len(dashboardOut.Data.Insights.TopCustomers))
	}
	if len(dashboardOut.Data.Insights.ReceivablesAging) != 5 {
		t.Fatalf("insights.receivables_aging = %d, want 5 buckets", len(dashboardOut.Data.Insights.ReceivablesAging))
	}
	if dashboardOut.Data.Insights.CollectionRatePercent <= 0 {
		t.Fatalf("collection rate = %v, want a positive value after full payment", dashboardOut.Data.Insights.CollectionRatePercent)
	}

	// Cross-tenant access to the new modules.
	other := env.register(t, "other-sales@sewio.test", "SuperSecret123", "Other", "Other Works")
	resp, _ = env.do(t, http.MethodGet, "/api/v1/orders/"+order.ID, other.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-tenant order status = %d, want 404", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/invoices/"+inv.ID, other.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-tenant invoice status = %d, want 404", resp.StatusCode)
	}
}

func TestInvoiceRounding(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "rounding@sewio.test", "SuperSecret123", "Rounding Owner", "Rounding Works")
	token := registered.Data.SessionToken
	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Round Buyer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data customer `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id":  customerOut.Data.ID,
		"invoice_date": time.Now().Format("2006-01-02"),
		"due_date":     time.Now().AddDate(0, 0, 15).Format("2006-01-02"),
		"lines": []map[string]string{{
			"description": "Rounding line", "quantity": "1", "unit_rate": "100.75", "tax_rate": "18",
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data invoice `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode invoice: %v", err)
	}
	if !decimal.RequireFromString(out.Data.GrandTotal).Equal(decimal.RequireFromString("119")) ||
		!decimal.RequireFromString(out.Data.RoundOff).Equal(decimal.RequireFromString("0.115")) {
		t.Fatalf("unexpected rounding: %+v", out.Data)
	}
}
