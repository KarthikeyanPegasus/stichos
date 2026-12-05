package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestDiscountSchemeFreightAndRoundingOnOrdersAndInvoices(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "pricing@sewio.test", "SuperSecret123", "Pricing Owner", "Pricing Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/settings/discount-schemes", token, map[string]any{
		"code": "EARLY10", "name": "Early bird", "discount_type": "percent",
		"discount_value": "10", "min_subtotal": "0", "active": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("scheme: %d %s", resp.StatusCode, body)
	}
	var customerID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO customers (tenant_id, code, name, status, gst_applicable)
		VALUES ($1,'CUS-PRC','Pricing Buyer','active',true) RETURNING id`, tenantID).Scan(&customerID); err != nil {
		t.Fatal(err)
	}
	line := map[string]any{"description": "Woven fabric", "quantity": "10", "unit_rate": "100",
		"tax_rate": "10", "discount_percent": "10"}
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
		"customer_id": customerID, "received_date": "2026-12-03", "promised_delivery_date": "2026-12-10",
		"order_discount_percent": "5", "scheme_code": "EARLY10",
		"freight_amount": "25", "rounding_mode": "up", "lines": []map[string]any{line},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("order: %d %s", resp.StatusCode, body)
	}
	var orderOut struct {
		Data salesOrder `json:"data"`
	}
	if err := json.Unmarshal(body, &orderOut); err != nil {
		t.Fatal(err)
	}
	order := orderOut.Data
	// Gross 1000, line discount 100, subtotal 900. Order 5% = 45, scheme 10% = 90,
	// net taxable 765, proportional tax 76.5, freight 25, rounding up to 867.
	if order.DiscountTotal != "235.0000" || order.SchemeDiscount != "90.0000" ||
		order.FreightTotal != "25.0000" || order.RoundOff != "0.5000" ||
		order.GrandTotal != "867.0000" || order.RoundingMode != "up" {
		t.Fatalf("order totals = %+v", order)
	}
	if len(order.Lines) != 1 || order.Lines[0].DiscountPercent != "10.0000" ||
		order.Lines[0].DiscountAmount != "100.0000" || order.Lines[0].LineSubtotal != "1000.0000" {
		t.Fatalf("order lines = %+v", order.Lines)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerID, "invoice_date": "2026-12-03", "due_date": "2027-01-02",
		"order_discount_percent": "5", "scheme_code": "EARLY10",
		"freight_amount": "25", "rounding_mode": "nearest",
		"lines": []map[string]any{line},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	if err := json.Unmarshal(body, &invoiceOut); err != nil {
		t.Fatal(err)
	}
	inv := invoiceOut.Data
	if inv.DiscountTotal != "235.0000" || inv.SchemeDiscount != "90.0000" ||
		inv.FreightTotal != "25.0000" || inv.RoundOff != "0.5000" ||
		inv.GrandTotal != "867.0000" || inv.RoundingMode != "nearest" {
		t.Fatalf("invoice totals = %+v", inv)
	}
	if len(inv.Lines) != 1 || inv.Lines[0].DiscountPercent != "10.0000" ||
		inv.Lines[0].DiscountAmount != "100.0000" || inv.Lines[0].TaxableAmount != "900.0000" {
		t.Fatalf("invoice lines = %+v", inv.Lines)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
		"customer_id": customerID, "received_date": "2026-12-03", "promised_delivery_date": "2026-12-10",
		"scheme_code": "MISSING", "lines": []map[string]any{map[string]any{
			"description": "Bad scheme", "quantity": "1", "unit_rate": "10", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "NOT_FOUND") {
		t.Fatalf("unknown scheme: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
		"customer_id": customerID, "received_date": "2026-12-03", "promised_delivery_date": "2026-12-10",
		"order_discount_percent": "100", "scheme_code": "EARLY10",
		"lines": []map[string]any{map[string]any{"description": "Too much", "quantity": "1",
			"unit_rate": "10", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "TOO_LARGE") {
		t.Fatalf("discount overflow: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/discount-schemes", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "EARLY10") {
		t.Fatalf("scheme list: %d %s", resp.StatusCode, body)
	}
	var schemeID string
	if err := env.pool.QueryRow(ctx, `SELECT id FROM discount_schemes WHERE tenant_id=$1 AND code='EARLY10'`,
		tenantID).Scan(&schemeID); err != nil {
		t.Fatal(err)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/settings/discount-schemes/"+schemeID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete scheme: %d", resp.StatusCode)
	}
}
