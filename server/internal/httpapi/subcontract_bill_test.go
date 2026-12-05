package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSubcontractBillReconciliationAndVendorQuality(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "subcontract@sewio.test", "SuperSecret123", "Sub Owner", "Sub Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var supplierID, workOrderID, operationID string
	if err := env.pool.QueryRow(ctx, `INSERT INTO suppliers (tenant_id, code, name) VALUES ($1,'SUP-SUB','Subcontractor') RETURNING id`, tenantID).Scan(&supplierID); err != nil {
		t.Fatal(err)
	}
	today := time.Now()
	date := func(days int) string { return today.AddDate(0, 0, days).Format("2006-01-02") }
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO work_orders (tenant_id, work_order_number, description, target_quantity, planned_start, planned_end, status)
		VALUES ($1,'WO-SUB-1','Subcontract job',100,$2,$2,'released') RETURNING id`, tenantID, date(-5)).Scan(&workOrderID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO outsourced_operations (tenant_id, work_order_id, supplier_id, operation, sent_quantity,
		  sent_date, returned_quantity, accepted_quantity, rejected_quantity, charges, status, updated_at)
		VALUES ($1,$2,$3,'Dyeing',100,$4,100,90,10,1000,'returned',now()) RETURNING id`,
		tenantID, workOrderID, supplierID, date(-5)).Scan(&operationID); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/subcontract-bills", token, map[string]any{
		"outsourced_operation_id": operationID, "bill_number": "SUB-001", "bill_date": date(0),
		"invoice_quantity": "90", "invoice_amount": "950",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("bill: %d %s", resp.StatusCode, body)
	}
	var bill struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &bill)
	resp, body = env.do(t, http.MethodPost, "/api/v1/subcontract-bills/"+bill.Data.ID+"/reconcile", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"disputed"`) ||
		!strings.Contains(string(body), `"expected_amount":"900.00"`) ||
		!strings.Contains(string(body), `"amount_variance":"50.00"`) {
		t.Fatalf("reconcile disputed: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/subcontract-bills", token, map[string]any{
		"outsourced_operation_id": operationID, "bill_number": "SUB-002", "bill_date": date(0),
		"invoice_quantity": "90", "invoice_amount": "900",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("bill2: %d %s", resp.StatusCode, body)
	}
	var bill2 struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &bill2)
	resp, body = env.do(t, http.MethodPost, "/api/v1/subcontract-bills/"+bill2.Data.ID+"/reconcile", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"matched"`) {
		t.Fatalf("reconcile matched: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/subcontract-bills", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "SUB-001") ||
		!strings.Contains(string(body), `"status":"disputed"`) {
		t.Fatalf("bills: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/subcontract-quality?from="+date(-30)+"&to="+date(0), token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"rejection_percent":"10.00"`) ||
		!strings.Contains(string(body), `"disputed_bills":1`) ||
		!strings.Contains(string(body), `"bill_variance":"50.00"`) ||
		!strings.Contains(string(body), `"jobs":1`) {
		t.Fatalf("quality report: %d %s", resp.StatusCode, body)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action IN ('procurement.subcontract_bill_created','procurement.subcontract_bill_reconciled')`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 4 {
		t.Fatalf("audits = %d", audits)
	}
}
