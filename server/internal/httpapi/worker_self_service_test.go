package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/auth"
)

func TestWorkerSelfServiceAttendanceAndPayslips(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "selfservice@sewio.test", "SuperSecret123", "Self Owner", "Self Works")
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	pinHash, err := auth.HashPassword("2468")
	if err != nil {
		t.Fatal(err)
	}
	var workerID, slug string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO workers (tenant_id, worker_code, name, wage_type, pin_hash)
		VALUES ($1,'W-SELF','Self Worker','monthly',$2) RETURNING id`, tenantID, pinHash).Scan(&workerID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT slug FROM tenants WHERE id=$1`, tenantID).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i, hours := range []string{"8", "7.5"} {
		if _, err := env.pool.Exec(ctx, `
			INSERT INTO worker_attendance (tenant_id, worker_id, attendance_date, status, hours, overtime_hours)
			VALUES ($1,$2,$3,'present',$4,0)`, tenantID, workerID,
			now.AddDate(0, 0, -i).Format("2006-01-02"), hours); err != nil {
			t.Fatal(err)
		}
	}
	var runID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO payroll_runs (tenant_id, period_start, period_end, status, total_amount)
		VALUES ($1,$2,$3,'posted',25000) RETURNING id`, tenantID,
		now.AddDate(0, -1, 0).Format("2006-01-02"), now.Format("2006-01-02")).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO payroll_lines (tenant_id, run_id, worker_id, worker_name, wage_type, rate,
		  paid_days, hours, amount, base_amount)
		VALUES ($1,$2,$3,'Self Worker','monthly',1000,26,200,25000,25000)`, tenantID, runID, workerID); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/worker/login", "", map[string]any{
		"tenant_slug": slug, "worker_code": "W-SELF", "pin": "2468",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login: %d %s", resp.StatusCode, body)
	}
	workerToken := ""
	for _, cookie := range resp.Cookies() {
		if cookie.Name == workerSessionCookie {
			workerToken = cookie.Value
		}
	}
	if workerToken == "" {
		t.Fatal("missing worker cookie")
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/worker/attendance?from="+now.AddDate(0, 0, -7).Format("2006-01-02")+"&to="+now.Format("2006-01-02"), workerToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"total_hours":15.5`) ||
		!strings.Contains(string(body), `"hours":"7.50"`) {
		t.Fatalf("attendance: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/worker/payslips", workerToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"amount":"25000.0000"`) ||
		!strings.Contains(string(body), `"status":"posted"`) {
		t.Fatalf("payslips: %d %s", resp.StatusCode, body)
	}
}
