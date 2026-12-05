package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestOrderApprovalRulesAndCreditHold(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "approval@sewio.test", "SuperSecret123", "Approval Owner", "Approval Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var customerID string
	if err := env.pool.QueryRow(ctx, `INSERT INTO customers (tenant_id, code, name, credit_limit) VALUES ($1,'CUS-APR','Approval Buyer',500) RETURNING id`,
		tenantID).Scan(&customerID); err != nil {
		t.Fatal(err)
	}
	resp, body := env.do(t, http.MethodPut, "/api/v1/settings/order-approval-rules", token, map[string]any{
		"rules": []map[string]any{{"name": "Large orders", "min_amount": "500", "active": true}},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rules: %d %s", resp.StatusCode, body)
	}
	today := time.Now().Format("2006-01-02")
	makeOrder := func() string {
		resp, body := env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
			"customer_id": customerID, "received_date": today,
			"promised_delivery_date": time.Now().AddDate(0, 0, 5).Format("2006-01-02"),
			"lines": []map[string]any{{"description": "Approval fabric", "quantity": "1",
				"unit_rate": "1000", "tax_rate": "0"}},
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("order: %d %s", resp.StatusCode, body)
		}
		var out struct {
			Data salesOrder `json:"data"`
		}
		_ = json.Unmarshal(body, &out)
		if out.Data.ApprovalStatus != "pending" || !out.Data.CreditHold {
			t.Fatalf("expected pending credit hold: %+v", out.Data)
		}
		return out.Data.ID
	}
	first := makeOrder()
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders/"+first+"/approval", token, map[string]any{
		"decision": "approve", "notes": "Credit approved by owner",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/orders/"+first, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"approval_status":"approved"`) ||
		!strings.Contains(string(body), `"credit_hold":false`) {
		t.Fatalf("approved order: %d %s", resp.StatusCode, body)
	}
	second := makeOrder()
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders/"+second+"/approval", token, map[string]any{
		"decision": "reject", "notes": "Over credit limit",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reject: %d %s", resp.StatusCode, body)
	}
	var status, approval string
	if err := env.pool.QueryRow(ctx, `SELECT status, approval_status FROM sales_orders WHERE tenant_id=$1 AND id=$2`,
		tenantID, second).Scan(&status, &approval); err != nil {
		t.Fatal(err)
	}
	if status != "cancelled" || approval != "rejected" {
		t.Fatalf("rejected order status=%s approval=%s", status, approval)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action IN ('sales_order.approval_approve','sales_order.approval_reject')`,
		tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 2 {
		t.Fatalf("audits = %d", audits)
	}
}
