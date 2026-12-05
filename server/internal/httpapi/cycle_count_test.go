package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCycleCountScheduleAndVarianceApproval(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "cycle@sewio.test", "SuperSecret123", "Cycle Owner", "Cycle Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var materialID, locationID string
	if err := env.pool.QueryRow(ctx, `INSERT INTO materials (tenant_id, code, name, standard_cost) VALUES ($1,'MAT-CC','Counted yarn',100) RETURNING id`,
		tenantID).Scan(&materialID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO warehouses (tenant_id, code, name, status) VALUES ($1,'CC','Cycle store','active') RETURNING id`,
		tenantID).Scan(&locationID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO inventory_balances (tenant_id, material_id, location_id, on_hand_quantity, reserved_quantity)
		VALUES ($1,$2,$3,10,0)`, tenantID, materialID, locationID); err != nil {
		t.Fatal(err)
	}
	resp, body := env.do(t, http.MethodPut, "/api/v1/settings/preferences", token,
		map[string]any{"inventory.variance_threshold": "100"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("threshold: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/cycle-counts", token, map[string]any{
		"name": "Weekly cycle", "location_id": locationID, "frequency": "weekly",
		"next_due": time.Now().Format("2006-01-02"), "active": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("schedule: %d %s", resp.StatusCode, body)
	}
	var scheduleOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &scheduleOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/inventory/cycle-counts", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"due":true`) {
		t.Fatalf("schedules: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/cycle-counts/"+scheduleOut.Data.ID+"/start", token, map[string]any{})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("start: %d %s", resp.StatusCode, body)
	}
	var countOut struct {
		Data struct {
			ID          string `json:"id"`
			CountNumber string `json:"count_number"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &countOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/inventory/stock-counts/"+countOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"expected_quantity":"10.000000"`) {
		t.Fatalf("count detail: %d %s", resp.StatusCode, body)
	}
	var detail struct {
		Data struct {
			Lines []struct {
				ID string `json:"id"`
			} `json:"lines"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &detail)
	if len(detail.Data.Lines) != 1 {
		t.Fatalf("count lines: %s", body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/inventory/stock-counts/"+countOut.Data.ID+"/lines", token, map[string]any{
		"lines": []map[string]string{{"id": detail.Data.Lines[0].ID, "counted_quantity": "8"}},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update lines: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/stock-counts/"+countOut.Data.ID+"/submit", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("submit: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/inventory/stock-counts/"+countOut.Data.ID+"/approval", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"pending"`) ||
		!strings.Contains(string(body), `"variance_value":"200.0000"`) {
		t.Fatalf("approval status: %d %s", resp.StatusCode, body)
	}
	// The normal approve path is blocked until variance approval.
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/stock-counts/"+countOut.Data.ID+"/approve", token, map[string]any{})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "VARIANCE_APPROVAL_REQUIRED") {
		t.Fatalf("approve blocked: %d %s", resp.StatusCode, body)
	}
	// Segregation of duties blocks the requester from deciding.
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/stock-counts/"+countOut.Data.ID+"/variance-decision", token,
		map[string]any{"decision": "approve"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "SEGREGATION") {
		t.Fatalf("self decision: %d %s", resp.StatusCode, body)
	}
	var otherUserID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO users (email, display_name, status) VALUES ('other-approver@sewio.test','Other Approver','active') RETURNING id`).
		Scan(&otherUserID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		UPDATE stock_count_approvals SET requested_by=$3
		WHERE tenant_id=$1 AND count_id=$2`, tenantID, countOut.Data.ID, otherUserID); err != nil {
		t.Fatal(err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/stock-counts/"+countOut.Data.ID+"/variance-decision", token,
		map[string]any{"decision": "approve", "reason": "Verified against floor count"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("variance decision: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/stock-counts/"+countOut.Data.ID+"/post", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post: %d %s", resp.StatusCode, body)
	}
	var onHand string
	if err := env.pool.QueryRow(ctx, `SELECT on_hand_quantity::text FROM inventory_balances WHERE tenant_id=$1 AND material_id=$2`,
		tenantID, materialID).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if onHand != "8.000000" {
		t.Fatalf("on hand = %s", onHand)
	}
	var approvals, audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM stock_count_approvals WHERE tenant_id=$1 AND count_id=$2 AND status='approved'`,
		tenantID, countOut.Data.ID).Scan(&approvals); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='stock_count.variance_approved'`,
		tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if approvals != 1 || audits != 1 {
		t.Fatalf("approvals=%d audits=%d", approvals, audits)
	}
	var nextDue string
	if err := env.pool.QueryRow(ctx, `SELECT next_due::text FROM cycle_count_schedules WHERE tenant_id=$1 AND id=$2`,
		tenantID, scheduleOut.Data.ID).Scan(&nextDue); err != nil {
		t.Fatal(err)
	}
	if nextDue != time.Now().AddDate(0, 0, 7).Format("2006-01-02") {
		t.Fatalf("next due = %s", nextDue)
	}
}
