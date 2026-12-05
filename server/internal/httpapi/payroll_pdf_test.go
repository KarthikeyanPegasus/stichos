package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPayslipAndEmployeeStatementPDFs(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "payslip@sewio.test", "SuperSecret123", "Payslip Owner", "Payslip Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/workers", token, map[string]any{
		"name": "Payroll Worker", "employment_type": "permanent", "wage_type": "monthly", "rate": "1000",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("worker: %d %s", resp.StatusCode, body)
	}
	var workerOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &workerOut)

	var runID, lineID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO payroll_runs (tenant_id, period_start, period_end, status, total_amount)
		VALUES ($1,'2026-11-01','2026-11-30','posted',1000) RETURNING id`, tenantID).Scan(&runID); err != nil {
		t.Fatalf("run: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO payroll_lines
			(tenant_id, run_id, worker_id, worker_name, wage_type, rate, paid_days, hours,
			 overtime_hours, piece_quantity, amount, notes)
		VALUES ($1,$2,$3,'Payroll Worker','monthly',1000,30,240,0,0,1000,'November salary')
		RETURNING id`, tenantID, runID, workerOut.Data.ID).Scan(&lineID); err != nil {
		t.Fatalf("line: %v", err)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/payroll/lines/"+lineID+"/payslip", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("payslip: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/workers/"+workerOut.Data.ID+"/statement", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("statement: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/payroll/lines/00000000-0000-0000-0000-000000000000/payslip", token, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing payslip = %d, want 404", resp.StatusCode)
	}
}
