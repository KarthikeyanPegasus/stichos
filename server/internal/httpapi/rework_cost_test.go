package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestReworkCostAndRootCauseAnalytics(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "rework@sewio.test", "SuperSecret123", "Rework Owner", "Rework Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodGet, "/api/v1/quality/rework-reason-codes", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Machine fault") ||
		!strings.Contains(string(body), "Process variation") {
		t.Fatalf("reason codes: %d %s", resp.StatusCode, body)
	}
	var defectID string
	today := time.Now()
	date := func(days int) string { return today.AddDate(0, 0, days).Format("2006-01-02") }
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO defects (tenant_id, code, description, severity, quantity, disposition, created_at)
		VALUES ($1,'DEF-SEAM','Open seam','major',10,'rework',now() - interval '2 days') RETURNING id`, tenantID).Scan(&defectID); err != nil {
		t.Fatal(err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/rework-orders", token, map[string]any{
		"defect_id": defectID, "quantity": "10", "due_date": date(3),
		"reason_code": "MACHINE", "cost_per_unit": "12.50", "notes": "Needle alignment",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("rework: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/rework-orders", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"reason_name":"Machine fault"`) ||
		!strings.Contains(string(body), `"total_cost":"125.00"`) {
		t.Fatalf("rework list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/rework-analytics?from="+date(-30)+"&to="+date(0), token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"total_cost":"125.00"`) ||
		!strings.Contains(string(body), `"cost_per_unit":"12.50"`) ||
		!strings.Contains(string(body), `"reason_code":"MACHINE"`) ||
		!strings.Contains(string(body), `"defect_code":"DEF-SEAM"`) ||
		!strings.Contains(string(body), `"quantity":"10.000000"`) {
		t.Fatalf("analytics: %d %s", resp.StatusCode, body)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='rework.created'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("audits = %d", audits)
	}
}
