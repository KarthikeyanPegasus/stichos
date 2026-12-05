package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPurchaseApprovalMatrix(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "matrix@sewio.test", "SuperSecret123", "Matrix Owner", "Matrix Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var supplierID, materialID string
	if err := env.pool.QueryRow(ctx, `INSERT INTO suppliers (tenant_id, code, name) VALUES ($1,'SUP-MX','Matrix Supplier') RETURNING id`,
		tenantID).Scan(&supplierID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO materials (tenant_id, code, name, standard_cost) VALUES ($1,'MAT-MX','Matrix material',100) RETURNING id`,
		tenantID).Scan(&materialID); err != nil {
		t.Fatal(err)
	}
	resp, body := env.do(t, http.MethodPut, "/api/v1/procurement/approval-rules", token, map[string]any{
		"rules": []map[string]any{{"name": "Over 1000", "min_amount": "1000", "min_approvals": 2, "active": true}},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rules: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/procurement/approval-rules", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"min_approvals":2`) {
		t.Fatalf("list rules: %d %s", resp.StatusCode, body)
	}
	today := time.Now().Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-orders", token, map[string]any{
		"supplier_id": supplierID, "order_date": today,
		"expected_date": time.Now().AddDate(0, 0, 7).Format("2006-01-02"),
		"lines": []map[string]any{{"material_id": materialID, "description": "Matrix material",
			"quantity": "1", "unit_rate": "1500", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("po: %d %s", resp.StatusCode, body)
	}
	var poOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &poOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-orders/"+poOut.Data.ID+"/submit", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"pending_approval"`) {
		t.Fatalf("submit: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/purchase-orders/"+poOut.Data.ID+"/approvals", token, nil)
	if resp.StatusCode != http.StatusOK || strings.Count(string(body), `"status":"pending"`) != 2 {
		t.Fatalf("approval steps: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-orders/"+poOut.Data.ID+"/approve", token,
		map[string]any{"reason": "Budget checked"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"pending_approval"`) {
		t.Fatalf("first approval: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/purchase-orders/"+poOut.Data.ID+"/approvals", token, nil)
	if strings.Count(string(body), `"status":"approved"`) != 1 || strings.Count(string(body), `"status":"pending"`) != 1 {
		t.Fatalf("after first: %s", body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-orders/"+poOut.Data.ID+"/approve", token,
		map[string]any{"reason": "Final approval"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"approved"`) {
		t.Fatalf("second approval: %d %s", resp.StatusCode, body)
	}
	var stepAudits, poStatus int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='purchase_order.approval_step'`,
		tenantID).Scan(&stepAudits); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM purchase_orders WHERE tenant_id=$1 AND id=$2 AND status='approved'`,
		tenantID, poOut.Data.ID).Scan(&poStatus); err != nil {
		t.Fatal(err)
	}
	if stepAudits != 2 || poStatus != 1 {
		t.Fatalf("audits=%d approved=%d", stepAudits, poStatus)
	}
}
