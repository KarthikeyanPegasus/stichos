package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPayrollAdvancesBonusDeductionsAndArrears(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "payadj@sewio.test", "SuperSecret123", "Pay Adj Owner", "Pay Adj Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/workers", token, map[string]any{
		"name": "Adj Worker", "wage_type": "daily", "rate": "100", "employment_type": "contract",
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
	workerID := workerOut.Data.ID

	periodStart := time.Now().AddDate(0, -1, -10)
	periodEnd := periodStart.AddDate(0, 0, 14)
	for day := 0; day < 10; day++ {
		date := periodStart.AddDate(0, 0, day).Format("2006-01-02")
		if _, err := env.pool.Exec(ctx, `
			INSERT INTO worker_attendance (tenant_id, worker_id, attendance_date, status, hours)
			VALUES ($1,$2,$3,'present',8)`, tenantID, workerID, date); err != nil {
			t.Fatalf("attendance: %v", err)
		}
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/payroll/runs", token, map[string]any{
		"period_start": periodStart.Format("2006-01-02"), "period_end": periodEnd.Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("payroll run: %d %s", resp.StatusCode, body)
	}
	var runOut struct {
		Data payrollRun `json:"data"`
	}
	_ = json.Unmarshal(body, &runOut)
	runID := runOut.Data.ID
	if len(runOut.Data.Lines) != 1 || runOut.Data.Lines[0].BaseAmount != "1000.0000" {
		t.Fatalf("base payroll: %+v", runOut.Data.Lines)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/workers/"+workerID+"/advances", token, map[string]any{
		"kind": "advance", "amount": "300", "issued_on": periodStart.Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("advance: %d %s", resp.StatusCode, body)
	}
	var advanceOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &advanceOut)

	post := func(input map[string]any) string {
		t.Helper()
		resp, body := env.do(t, http.MethodPost, "/api/v1/payroll/runs/"+runID+"/adjustments", token, input)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("adjustment: %d %s", resp.StatusCode, body)
		}
		var out struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &out)
		return out.Data.ID
	}
	recoveryID := post(map[string]any{"worker_id": workerID, "type": "advance_recovery", "amount": "200", "advance_id": advanceOut.Data.ID})
	post(map[string]any{"worker_id": workerID, "type": "bonus", "amount": "50"})
	post(map[string]any{"worker_id": workerID, "type": "arrears", "amount": "25"})
	deductionID := post(map[string]any{"worker_id": workerID, "type": "deduction", "amount": "75"})

	resp, body = env.do(t, http.MethodGet, "/api/v1/payroll/runs/"+runID, token, nil)
	_ = json.Unmarshal(body, &runOut)
	line := runOut.Data.Lines[0]
	if line.BaseAmount != "1000.0000" || line.Bonus != "50.0000" || line.Arrears != "25.0000" ||
		line.Deductions != "75.0000" || line.AdvanceRecovery != "200.0000" || line.Amount != "800.0000" {
		t.Fatalf("adjusted line: %+v", line)
	}
	if runOut.Data.TotalAmount != "800.0000" {
		t.Fatalf("run total = %s", runOut.Data.TotalAmount)
	}
	var balance string
	if err := env.pool.QueryRow(ctx, `SELECT balance::text FROM worker_advances WHERE tenant_id=$1 AND id=$2`,
		tenantID, advanceOut.Data.ID).Scan(&balance); err != nil {
		t.Fatalf("advance balance: %v", err)
	}
	if balance != "100.0000" {
		t.Fatalf("advance balance = %s, want 100", balance)
	}

	resp, _ = env.do(t, http.MethodDelete, "/api/v1/payroll/runs/"+runID+"/adjustments/"+deductionID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete deduction = %d", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/payroll/runs/"+runID+"/adjustments/"+recoveryID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete recovery = %d", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/payroll/runs/"+runID+"/adjustments", token, nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), "advance_recovery") ||
		strings.Contains(string(body), `"type":"deduction"`) {
		t.Fatalf("adjustments after delete: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/payroll/runs/"+runID, token, nil)
	_ = json.Unmarshal(body, &runOut)
	if runOut.Data.Lines[0].Amount != "1075.0000" {
		t.Fatalf("net after deletes = %s, want 1075", runOut.Data.Lines[0].Amount)
	}
}
