package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func decodeDataID(t *testing.T, body []byte) string {
	t.Helper()
	var out struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.Data.ID == "" {
		t.Fatalf("decode id: %v body=%s", err, body)
	}
	return out.Data.ID
}

func createTestCustomer(t *testing.T, env *testEnv, token, name string) string {
	t.Helper()
	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": name})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	return decodeDataID(t, body)
}

func createTestOrder(t *testing.T, env *testEnv, token, customerID string, extra map[string]any) salesOrder {
	t.Helper()
	today := time.Now().Format("2006-01-02")
	payload := map[string]any{
		"customer_id": customerID, "received_date": today, "promised_delivery_date": time.Now().AddDate(0, 0, 7).Format("2006-01-02"),
		"lines": []map[string]any{{"description": "Shirt", "quantity": "10", "unit": "pcs",
			"unit_rate": "100", "tax_rate": "5", "discount_percent": "0"}},
	}
	for k, v := range extra {
		payload[k] = v
	}
	resp, body := env.do(t, http.MethodPost, "/api/v1/orders", token, payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("order: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data salesOrder `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode order: %v", err)
	}
	return out.Data
}

func TestCancelledOrderRejectsInvoicesWorkOrdersAndReconciles(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "cancel-order@sewio.test", "SuperSecret123", "Cancel Owner", "Cancel Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()
	customerID := createTestCustomer(t, env, token, "Cancel Buyer")
	today := time.Now().Format("2006-01-02")

	resp, body := env.do(t, http.MethodPost, "/api/v1/products", token, map[string]any{"sku": "CANCEL-P", "name": "Cancel Shirt"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("product: %d %s", resp.StatusCode, body)
	}
	productID := decodeDataID(t, body)
	resp, body = env.do(t, http.MethodPost, "/api/v1/warehouses", token, map[string]any{"name": "Main"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("warehouse: %d %s", resp.StatusCode, body)
	}
	warehouseID := decodeDataID(t, body)
	resp, body = env.do(t, http.MethodPost, "/api/v1/materials", token, map[string]any{"code": "CANCEL-M", "name": "Cancel Yarn"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("material: %d %s", resp.StatusCode, body)
	}
	materialID := decodeDataID(t, body)
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/receipts", token, map[string]any{
		"material_id": materialID, "location_id": warehouseID, "quantity": "10",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("receipt: %d %s", resp.StatusCode, body)
	}

	order := createTestOrder(t, env, token, customerID, nil)
	// Draft invoice, open work order and reservation must all be reconciled on cancellation.
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerID, "order_id": order.ID, "invoice_date": today, "due_date": today,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("draft invoice: %d %s", resp.StatusCode, body)
	}
	invoiceID := decodeDataID(t, body)
	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders", token, map[string]any{
		"sales_order_id": order.ID, "description": "WO for order", "product_id": productID, "target_quantity": "10",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("work order: %d %s", resp.StatusCode, body)
	}
	woID := decodeDataID(t, body)
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/reservations", token, map[string]any{
		"material_id": materialID, "location_id": warehouseID, "quantity": "4",
		"source_type": "sales_order", "source_id": order.ID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("reservation: %d %s", resp.StatusCode, body)
	}

	// Empty cancellation reason is rejected.
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders/"+order.ID+"/cancel", token, map[string]any{})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("cancel without reason = %d %s, want 422", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders/"+order.ID+"/cancel", token, map[string]any{"reason": "Buyer cancelled order"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"cancelled"`) {
		t.Fatalf("cancel order: %d %s", resp.StatusCode, body)
	}
	var invoiceStatus, woStatus, reservationStatus string
	var reserved decimal.Decimal
	if err := env.pool.QueryRow(ctx, `SELECT status FROM sales_invoices WHERE tenant_id=$1 AND id=$2`, tenantID, invoiceID).Scan(&invoiceStatus); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT status FROM work_orders WHERE tenant_id=$1 AND id=$2`, tenantID, woID).Scan(&woStatus); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT status FROM stock_reservations WHERE tenant_id=$1 AND source_id=$2`, tenantID, order.ID).Scan(&reservationStatus); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT reserved_quantity FROM inventory_balances WHERE tenant_id=$1 AND material_id=$2 AND location_id=$3`, tenantID, materialID, warehouseID).Scan(&reserved); err != nil {
		t.Fatal(err)
	}
	if invoiceStatus != "void" || woStatus != "cancelled" || reservationStatus != "released" || !reserved.IsZero() {
		t.Fatalf("reconciliation failed: invoice=%s wo=%s reservation=%s reserved=%s", invoiceStatus, woStatus, reservationStatus, reserved)
	}
	var reason string
	if err := env.pool.QueryRow(ctx, `SELECT COALESCE(reason,'') FROM audit_logs WHERE tenant_id=$1 AND action='order.cancelled' AND entity_id=$2 ORDER BY created_at DESC LIMIT 1`, tenantID, order.ID).Scan(&reason); err != nil || reason != "Buyer cancelled order" {
		t.Fatalf("audit reason=%q err=%v", reason, err)
	}

	// Cancelled/closed orders reject new invoices, work orders and production entries.
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerID, "order_id": order.ID, "invoice_date": today, "due_date": today,
		"lines": []map[string]any{{"description": "Late invoice", "quantity": "1", "unit_rate": "100", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "INVALID_STATE") {
		t.Fatalf("invoice on cancelled order = %d %s, want 422 INVALID_STATE", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders", token, map[string]any{
		"sales_order_id": order.ID, "description": "Late WO", "product_id": productID, "target_quantity": "1",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "INVALID_STATE") {
		t.Fatalf("work order on cancelled order = %d %s, want 422 INVALID_STATE", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/production-entries", token, map[string]any{
		"work_order_id": woID, "production_date": today, "good_quantity": "1",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "INVALID_STATE") {
		t.Fatalf("production on cancelled work order = %d %s, want 422 INVALID_STATE", resp.StatusCode, body)
	}

	// An issued invoice blocks cancellation so no receivable is stranded on a cancelled order.
	order2 := createTestOrder(t, env, token, customerID, nil)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerID, "order_id": order2.ID, "invoice_date": today, "due_date": today,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice2: %d %s", resp.StatusCode, body)
	}
	invoice2 := decodeDataID(t, body)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoice2+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue2: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders/"+order2.ID+"/cancel", token, map[string]any{"reason": "Trying to cancel billed order"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "ACTIVE_INVOICE") {
		t.Fatalf("cancel billed order = %d %s, want 422 ACTIVE_INVOICE", resp.StatusCode, body)
	}
	var order2Status string
	if err := env.pool.QueryRow(ctx, `SELECT status FROM sales_orders WHERE tenant_id=$1 AND id=$2`, tenantID, order2.ID).Scan(&order2Status); err != nil {
		t.Fatal(err)
	}
	if order2Status == "cancelled" {
		t.Fatal("billed order was cancelled")
	}
}

func TestStarterPlanPremiumRoutesAreGated(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "gating@sewio.test", "SuperSecret123", "Gate Owner", "Gate Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	var starterID string
	if err := env.pool.QueryRow(t.Context(), `SELECT id FROM plans WHERE code='starter'`).Scan(&starterID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(t.Context(), `
		UPDATE subscriptions SET plan_id=$2 WHERE tenant_id=$1`, tenantID, starterID); err != nil {
		t.Fatal(err)
	}
	gated := []string{
		"/api/v1/procurement/reorder-suggestions",
		"/api/v1/production/capacity",
		"/api/v1/reports/profitability",
		"/api/v1/reports/anomalies",
		"/api/v1/reports/buyer-cohorts",
		"/api/v1/custom-reports",
	}
	for _, path := range gated {
		resp, body := env.do(t, http.MethodGet, path, token, nil)
		if resp.StatusCode != http.StatusPaymentRequired || !strings.Contains(string(body), "FEATURE_DISABLED") {
			t.Fatalf("%s on Starter = %d %s, want 402 FEATURE_DISABLED", path, resp.StatusCode, body)
		}
	}
	resp, body := env.do(t, http.MethodGet, "/api/v1/reports/sales-summary", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("core sales report on Starter = %d %s", resp.StatusCode, body)
	}
	// Worker role template no longer grants broad sales-order access.
	var workerHasOrders bool
	if err := env.pool.QueryRow(t.Context(), `
		SELECT EXISTS(
			SELECT 1 FROM roles r JOIN role_permissions rp ON rp.role_id=r.id
			JOIN permissions p ON p.id=rp.permission_id
			WHERE r.tenant_id=$1 AND r.is_system AND r.code='worker' AND p.code='orders.view')`, tenantID).Scan(&workerHasOrders); err != nil {
		t.Fatal(err)
	}
	if workerHasOrders {
		t.Fatal("worker role still grants orders.view")
	}
}

func TestStructuredVariantOrderLinesPropagate(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "variants@sewio.test", "SuperSecret123", "Variant Owner", "Variant Works")
	token := reg.Data.SessionToken
	ctx := t.Context()
	customerID := createTestCustomer(t, env, token, "Variant Buyer")

	resp, body := env.do(t, http.MethodPost, "/api/v1/products", token, map[string]any{"sku": "TEE", "name": "Cotton Tee"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("product: %d %s", resp.StatusCode, body)
	}
	productID := decodeDataID(t, body)
	resp, body = env.do(t, http.MethodPost, "/api/v1/products/"+productID+"/variants", token, map[string]any{
		"variant_code": "TEE-NAVY-M", "size": "M", "color": "Navy",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("variant: %d %s", resp.StatusCode, body)
	}
	variantID := decodeDataID(t, body)

	order := createTestOrder(t, env, token, customerID, map[string]any{
		"lines": []map[string]any{{
			"product_id": productID, "variant_id": variantID, "quantity": "5", "unit": "pcs",
			"unit_rate": "250", "tax_rate": "5", "discount_percent": "0",
		}},
	})
	if len(order.Lines) != 1 || order.Lines[0].VariantID == nil || *order.Lines[0].VariantID != variantID ||
		order.Lines[0].Size == nil || *order.Lines[0].Size != "M" || order.Lines[0].Color == nil ||
		*order.Lines[0].Color != "Navy" || !strings.Contains(order.Lines[0].Description, "TEE-NAVY-M") {
		t.Fatalf("order variant snapshot not stored: %+v", order.Lines)
	}
	today := time.Now().Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerID, "order_id": order.ID, "invoice_date": today, "due_date": today,
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"variant_code":"TEE-NAVY-M"`) ||
		!strings.Contains(string(body), `"size":"M"`) || !strings.Contains(string(body), `"color":"Navy"`) {
		t.Fatalf("invoice variant propagation: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries", token, map[string]any{
		"order_id": order.ID, "delivery_date": today,
		"lines": []map[string]any{{"order_line_id": order.Lines[0].ID, "quantity": "5"}},
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"variant_code":"TEE-NAVY-M"`) {
		t.Fatalf("delivery variant propagation: %d %s", resp.StatusCode, body)
	}
	deliveryID := decodeDataID(t, body)
	resp, body = env.do(t, http.MethodGet, "/api/v1/deliveries/"+deliveryID+"/packing-list", token, nil)
	if resp.StatusCode != http.StatusOK || len(body) < 4 || string(body[:4]) != "%PDF" {
		t.Fatalf("packing list PDF: %d", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders", token, map[string]any{
		"sales_order_id": order.ID, "description": "Variant WO", "product_id": productID,
		"variant_id": variantID, "target_quantity": "5",
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"variant_code":"TEE-NAVY-M"`) ||
		!strings.Contains(string(body), `"variant_breakdown"`) {
		t.Fatalf("work order variant breakdown: %d %s", resp.StatusCode, body)
	}
	// Cross-tenant variant references are rejected.
	other := env.register(t, "variant-other@sewio.test", "SuperSecret123", "Other", "Other Works")
	otherCustomer := createTestCustomer(t, env, other.Data.SessionToken, "Other Buyer")
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders", other.Data.SessionToken, map[string]any{
		"customer_id": otherCustomer, "received_date": today, "promised_delivery_date": today,
		"lines": []map[string]any{{"variant_id": variantID, "quantity": "1", "unit": "pcs", "unit_rate": "1", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("cross-tenant variant = %d %s, want 422", resp.StatusCode, body)
	}
	_ = ctx
}

func TestProductionConsumesBOMAndBlocksShortage(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "materials@sewio.test", "SuperSecret123", "Material Owner", "Material Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/warehouses", token, map[string]any{"name": "Main"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("warehouse: %d %s", resp.StatusCode, body)
	}
	warehouseID := decodeDataID(t, body)
	resp, body = env.do(t, http.MethodPost, "/api/v1/products", token, map[string]any{"sku": "BOM-SHIRT", "name": "BOM Shirt"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("product: %d %s", resp.StatusCode, body)
	}
	productID := decodeDataID(t, body)
	resp, body = env.do(t, http.MethodPost, "/api/v1/materials", token, map[string]any{"code": "BOM-YARN", "name": "BOM Yarn"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("material: %d %s", resp.StatusCode, body)
	}
	materialID := decodeDataID(t, body)
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/receipts", token, map[string]any{
		"material_id": materialID, "location_id": warehouseID, "quantity": "10",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("receipt: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/products/"+productID+"/boms", token, map[string]any{
		"yield_quantity": "1",
		"lines":          []map[string]string{{"material_id": materialID, "quantity_per_yield": "2", "waste_percent": "10"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("bom: %d %s", resp.StatusCode, body)
	}
	bomID := decodeDataID(t, body)
	resp, body = env.do(t, http.MethodPost, "/api/v1/boms/"+bomID+"/release", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("release bom: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders", token, map[string]any{
		"description": "Consume BOM", "product_id": productID, "target_quantity": "5",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("work order: %d %s", resp.StatusCode, body)
	}
	woID := decodeDataID(t, body)
	for _, action := range []string{"release", "start"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders/"+woID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("wo %s: %d %s", action, resp.StatusCode, body)
		}
	}
	today := time.Now().Format("2006-01-02")
	// 5 good units require 5 * 2 * 1.10 = 11, but only 10 is on hand: blocked.
	resp, body = env.do(t, http.MethodPost, "/api/v1/production-entries", token, map[string]any{
		"work_order_id": woID, "production_date": today, "input_quantity": "5", "good_quantity": "5",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "INSUFFICIENT_MATERIALS") {
		t.Fatalf("shortage production entry = %d %s, want 422 INSUFFICIENT_MATERIALS", resp.StatusCode, body)
	}
	var entries int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM production_entries WHERE tenant_id=$1`, tenantID).Scan(&entries); err != nil {
		t.Fatal(err)
	}
	if entries != 0 {
		t.Fatalf("production entry persisted despite shortage: %d", entries)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/receipts", token, map[string]any{
		"material_id": materialID, "location_id": warehouseID, "quantity": "5",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("second receipt: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/production-entries", token, map[string]any{
		"work_order_id": woID, "production_date": today, "input_quantity": "5", "good_quantity": "5",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("production entry after stock: %d %s", resp.StatusCode, body)
	}
	var onHand decimal.Decimal
	var txnLines int
	if err := env.pool.QueryRow(ctx, `
		SELECT on_hand_quantity FROM inventory_balances
		WHERE tenant_id=$1 AND material_id=$2 AND location_id=$3`, tenantID, materialID, warehouseID).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if !onHand.Equal(decimal.RequireFromString("4")) {
		t.Fatalf("on hand after BOM consumption = %s, want 4", onHand)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM inventory_transaction_lines l
		JOIN inventory_transactions t ON t.tenant_id=l.tenant_id AND t.id=l.transaction_id
		WHERE t.tenant_id=$1 AND t.transaction_type='production_consumption' AND t.source_document_type='production_entry'`,
		tenantID).Scan(&txnLines); err != nil {
		t.Fatal(err)
	}
	if txnLines != 1 {
		t.Fatalf("production consumption lines = %d, want 1", txnLines)
	}
}

func TestTenantOwnerCannotSelfChangePlanWithoutPayment(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	if _, err := env.pool.Exec(t.Context(), `
		UPDATE platform_signup_defaults SET default_plan_code='starter', trial_days=14 WHERE singleton`); err != nil {
		t.Fatalf("seed starter defaults: %v", err)
	}
	reg := env.register(t, "plan-bypass@sewio.test", "SuperSecret123", "Bypass Owner", "Bypass Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	for _, plan := range []string{"growth", "enterprise", "starter"} {
		resp, body := env.do(t, http.MethodPost, "/api/v1/settings/subscription/change", token, map[string]any{"plan_code": plan})
		if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "FORBIDDEN") {
			t.Fatalf("owner self-change to %s = %d %s, want 403 FORBIDDEN", plan, resp.StatusCode, body)
		}
		var code string
		if err := env.pool.QueryRow(t.Context(), `
			SELECT p.code FROM subscriptions s JOIN plans p ON p.id=s.plan_id
			WHERE s.tenant_id=$1 ORDER BY s.created_at DESC LIMIT 1`, tenantID).Scan(&code); err != nil {
			t.Fatal(err)
		}
		if code != "starter" {
			t.Fatalf("plan changed after rejected %s request: %s", plan, code)
		}
	}
	resp, body := env.do(t, http.MethodGet, "/api/v1/suppliers", token, nil)
	if resp.StatusCode != http.StatusPaymentRequired || !strings.Contains(string(body), "FEATURE_DISABLED") {
		t.Fatalf("premium route after rejected upgrade = %d %s, want 402", resp.StatusCode, body)
	}
}

func TestMachineStatusValidation(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "machine-status@sewio.test", "SuperSecret123", "Machine Owner", "Machine Works")
	token := reg.Data.SessionToken
	resp, body := env.do(t, http.MethodPost, "/api/v1/machines", token, map[string]any{
		"name": "Bad Status Machine", "status": "active",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "VALIDATION_ERROR") {
		t.Fatalf("invalid machine status = %d %s, want 422 VALIDATION_ERROR", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/machines", token, map[string]any{
		"name": "Good Machine", "status": "available",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("valid machine = %d %s", resp.StatusCode, body)
	}
	machineID := decodeDataID(t, body)
	resp, body = env.do(t, http.MethodPatch, "/api/v1/machines/"+machineID, token, map[string]any{
		"name": "Good Machine", "status": "active",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "VALIDATION_ERROR") {
		t.Fatalf("invalid machine update status = %d %s, want 422 VALIDATION_ERROR", resp.StatusCode, body)
	}
}

func TestMetricsRejectsProxiedPublicRequests(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	resp, _ := env.doWithHeaders(t, http.MethodGet, "/metrics", "", nil, map[string]string{
		"X-Forwarded-For": "203.0.113.10",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("proxied public metrics = %d, want 403", resp.StatusCode)
	}
}
