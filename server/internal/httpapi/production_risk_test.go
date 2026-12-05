package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/scheduler"
)

func TestProductionRiskReportAndAlerts(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "risk@sewio.test", "SuperSecret123", "Risk Owner", "Risk Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()
	today := time.Now()
	date := func(days int) string { return today.AddDate(0, 0, days).Format("2006-01-02") }

	var overdueID, atRiskID, safeID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO work_orders (tenant_id, work_order_number, description, target_quantity, completed_quantity,
		  planned_start, planned_end, status) VALUES ($1,'WO-RISK-1','Overdue order',100,20,$2,$3,'in_progress') RETURNING id`,
		tenantID, date(-10), date(-3)).Scan(&overdueID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO work_orders (tenant_id, work_order_number, description, target_quantity, completed_quantity,
		  planned_start, planned_end, status) VALUES ($1,'WO-RISK-2','At risk order',100,5,$2,$3,'released') RETURNING id`,
		tenantID, date(-5), date(3)).Scan(&atRiskID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO work_orders (tenant_id, work_order_number, description, target_quantity, completed_quantity,
		  planned_start, planned_end, status) VALUES ($1,'WO-RISK-3','Safe order',100,50,$2,$3,'in_progress') RETURNING id`,
		tenantID, date(0), date(20)).Scan(&safeID); err != nil {
		t.Fatal(err)
	}

	if _, err := env.pool.Exec(ctx, `
		INSERT INTO work_order_stages (tenant_id, work_order_id, stage_code, name, sequence,
		  planned_quantity, good_quantity, planned_start, planned_end, status)
		VALUES ($1,$2,'STITCH','Stitching',1,100,30,$3,$4,'in_progress'),
		       ($1,$5,'STITCH','Stitching',1,100,40,$3,$6,'in_progress')`,
		tenantID, overdueID, date(-10), date(-2), atRiskID, date(2)); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/reports/production-at-risk", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"overdue_orders":1`) ||
		!strings.Contains(string(body), `"delayed_stages":1`) ||
		!strings.Contains(string(body), "WO-RISK-1") || !strings.Contains(string(body), `"severity":"high"`) ||
		!strings.Contains(string(body), `"bottlenecks":1`) {
		t.Fatalf("risk report: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), "WO-RISK-3") {
		t.Fatalf("safe order should not be in the risk window: %s", body)
	}
	worker := scheduler.NewProductionRiskWorker(env.pool)
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("risk worker: %v", err)
	}
	var alerts int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE tenant_id=$1 AND event_key='production.at_risk'`, tenantID).Scan(&alerts); err != nil {
		t.Fatal(err)
	}
	if alerts == 0 {
		t.Fatal("expected at-risk notification")
	}
}
