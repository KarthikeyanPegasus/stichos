package httpapi

import (
	"encoding/json"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestReportCatalogueEndpoints(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "reports@sewio.test", "SuperSecret123", "Reports Owner", "Reports Works")
	token := reg.Data.SessionToken
	endpoints := []string{
		"/api/v1/reports/sales-summary",
		"/api/v1/reports/stock-valuation",
		"/api/v1/reports/production?group_by=worker",
		"/api/v1/reports/material-consumption",
		"/api/v1/reports/procurement",
		"/api/v1/reports/quality",
		"/api/v1/reports/dispatch",
		"/api/v1/reports/profitability",
		"/api/v1/reports/labour",
		"/api/v1/reports/order-register",
		"/api/v1/reports/stock-ledger",
		"/api/v1/reports/shortage",
		"/api/v1/reports/machine-utilisation",
		"/api/v1/reports/expenses",
		"/api/v1/reports/tax-summary",
	}
	for _, endpoint := range endpoints {
		resp, body := env.do(t, http.MethodGet, endpoint, token, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", endpoint, resp.StatusCode, body)
		}
	}
}

func TestPayrollCalculation(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "payroll@sewio.test", "SuperSecret123", "Payroll Owner", "Payroll Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/workers", token, map[string]any{
		"name": "Daily Worker", "wage_type": "daily", "rate": "500",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("worker: %d %s", resp.StatusCode, body)
	}
	var workerOut struct {
		Data worker `json:"data"`
	}
	_ = json.Unmarshal(body, &workerOut)
	start := time.Now().AddDate(0, 0, -6).Format("2006-01-02")
	end := time.Now().Format("2006-01-02")
	for i, status := range []string{"present", "present", "half_day"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/attendance", token, map[string]any{
			"worker_id":       workerOut.Data.ID,
			"attendance_date": time.Now().AddDate(0, 0, -i).Format("2006-01-02"),
			"status":          status, "hours": "8",
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("attendance: %d %s", resp.StatusCode, body)
		}
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/payroll/runs", token, map[string]any{
		"period_start": start, "period_end": end,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("payroll: %d %s", resp.StatusCode, body)
	}
	var run struct {
		Data payrollRun `json:"data"`
	}
	_ = json.Unmarshal(body, &run)
	if len(run.Data.Lines) != 1 || !decimal.RequireFromString(run.Data.TotalAmount).Equal(decimal.RequireFromString("1250")) {
		t.Fatalf("unexpected payroll: %+v", run.Data)
	}
	for _, action := range []string{"approve", "post"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/payroll/runs/"+run.Data.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"`+map[string]string{"approve": "approved", "post": "posted"}[action]+`"`) {
			t.Fatalf("payroll %s: %d %s", action, resp.StatusCode, body)
		}
	}
}

func TestMalwareScanHook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test scanner executables use Unix-only /usr/bin/true and /usr/bin/false")
	}
	if err := runMalwareScan(t.Context(), "/usr/bin/true", "dummy"); err != nil {
		t.Fatalf("clean scan failed: %v", err)
	}
	if err := runMalwareScan(t.Context(), "/usr/bin/false", "dummy"); err == nil {
		t.Fatal("expected failing scanner to return an error")
	}
}
