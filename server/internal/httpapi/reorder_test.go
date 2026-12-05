package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestReorderSuggestionsGenerateDraftPOs(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "reorder@sewio.test", "SuperSecret123", "Reorder Owner", "Reorder Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var supplierID, materialID string
	if err := env.pool.QueryRow(ctx, `INSERT INTO suppliers (tenant_id, code, name) VALUES ($1,'SUP-RE','Reorder Supplier') RETURNING id`,
		tenantID).Scan(&supplierID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO materials (tenant_id, code, name, reorder_level, reorder_quantity, standard_cost)
		VALUES ($1,'MAT-RE','Reorder yarn',100,50,10) RETURNING id`, tenantID).Scan(&materialID); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/procurement/reorder-suggestions", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"suggested_quantity":"100.00"`) ||
		!strings.Contains(string(body), `"supplier_id":""`) {
		t.Fatalf("initial suggestions: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/procurement/material-suppliers", token, map[string]any{
		"material_id": materialID, "supplier_id": supplierID, "lead_time_days": 5,
		"last_unit_cost": "12.50", "auto_reorder": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mapping: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/procurement/reorder-suggestions", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Reorder Supplier") ||
		!strings.Contains(string(body), `"lead_time_days":5`) || !strings.Contains(string(body), `"unit_cost":"12.50"`) {
		t.Fatalf("mapped suggestions: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/procurement/reorder-suggestions/generate", token, map[string]any{})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"orders_created":1`) ||
		!strings.Contains(string(body), `"materials_ordered":1`) {
		t.Fatalf("generate: %d %s", resp.StatusCode, body)
	}
	var poNumber, status, grand, qty, rate string
	var lines int
	if err := env.pool.QueryRow(ctx, `
		SELECT po.po_number, po.status, po.grand_total::text,
		       (SELECT quantity::text FROM purchase_order_lines l WHERE l.tenant_id=po.tenant_id AND l.purchase_order_id=po.id LIMIT 1),
		       (SELECT unit_rate::text FROM purchase_order_lines l WHERE l.tenant_id=po.tenant_id AND l.purchase_order_id=po.id LIMIT 1),
		       (SELECT count(*) FROM purchase_order_lines l WHERE l.tenant_id=po.tenant_id AND l.purchase_order_id=po.id)
		FROM purchase_orders po WHERE po.tenant_id=$1 AND po.supplier_id=$2`, tenantID, supplierID).
		Scan(&poNumber, &status, &grand, &qty, &rate, &lines); err != nil {
		t.Fatalf("po: %v", err)
	}
	if status != "draft" || grand != "1250.0000" || qty != "100.000000" || rate != "12.5000" || lines != 1 {
		t.Fatalf("po number=%s status=%s grand=%s qty=%s rate=%s lines=%d", poNumber, status, grand, qty, rate, lines)
	}
	var expected string
	if err := env.pool.QueryRow(ctx, `SELECT expected_date::text FROM purchase_orders WHERE tenant_id=$1 AND po_number=$2`,
		tenantID, poNumber).Scan(&expected); err != nil {
		t.Fatal(err)
	}
	if expected != time.Now().AddDate(0, 0, 5).Format("2006-01-02") {
		t.Fatalf("expected date = %s", expected)
	}
	var actions int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM reorder_actions WHERE tenant_id=$1 AND material_id=$2 AND status='open'`,
		tenantID, materialID).Scan(&actions); err != nil {
		t.Fatal(err)
	}
	if actions != 1 {
		t.Fatalf("reorder actions = %d", actions)
	}
	// An open generated PO suppresses the material from further suggestions.
	resp, body = env.do(t, http.MethodGet, "/api/v1/procurement/reorder-suggestions", token, nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), materialID) {
		t.Fatalf("suggestions after generation: %d %s", resp.StatusCode, body)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='procurement.reorder_generated'`,
		tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("audits = %d", audits)
	}
}
