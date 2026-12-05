package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestProductionGanttAndDragRescheduleConflict(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "gantt@sewio.test", "SuperSecret123", "Gantt Owner", "Gantt Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var workerID, orderID, stage1, stage2 string
	if err := env.pool.QueryRow(ctx, `INSERT INTO workers (tenant_id, worker_code, name, wage_type) VALUES ($1,'W-GANTT','Gantt Worker','monthly') RETURNING id`, tenantID).Scan(&workerID); err != nil {
		t.Fatal(err)
	}
	today := time.Now()
	date := func(days int) string { return today.AddDate(0, 0, days).Format("2006-01-02") }
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO work_orders (tenant_id, work_order_number, description, target_quantity, planned_start, planned_end, status)
		VALUES ($1,'WO-GANTT-1','Gantt shirt',100,$2,$3,'released') RETURNING id`, tenantID, date(0), date(10)).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO work_order_stages (tenant_id, work_order_id, stage_code, name, sequence, planned_quantity,
		  planned_start, planned_end, assigned_worker_id, status)
		VALUES ($1,$2,'CUT','Cutting',1,100,$3,$4,$5,'in_progress') RETURNING id`,
		tenantID, orderID, date(0), date(3), workerID).Scan(&stage1); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO work_order_stages (tenant_id, work_order_id, stage_code, name, sequence, planned_quantity,
		  planned_start, planned_end, assigned_worker_id, status)
		VALUES ($1,$2,'STITCH','Stitching',2,100,$3,$4,$5,'ready') RETURNING id`,
		tenantID, orderID, date(2), date(5), workerID).Scan(&stage2); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/production/gantt?from="+date(-7)+"&to="+date(20), token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Cutting") ||
		!strings.Contains(string(body), `"conflicts":2`) {
		t.Fatalf("gantt: %d %s", resp.StatusCode, body)
	}
	// Moving stitching over cutting conflicts with the same worker.
	resp, body = env.do(t, http.MethodPatch, "/api/v1/work-order-stages/"+stage2+"/schedule", token, map[string]any{
		"planned_start": date(1), "planned_end": date(4),
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "SCHEDULE_CONFLICT") {
		t.Fatalf("conflict: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/work-order-stages/"+stage2+"/schedule", token, map[string]any{
		"planned_start": date(1), "planned_end": date(4), "force": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("force schedule: %d %s", resp.StatusCode, body)
	}
	var plannedStart, plannedEnd string
	if err := env.pool.QueryRow(ctx, `
		SELECT planned_start::text, planned_end::text FROM work_order_stages WHERE tenant_id=$1 AND id=$2`,
		tenantID, stage2).Scan(&plannedStart, &plannedEnd); err != nil {
		t.Fatal(err)
	}
	if plannedStart != date(1) || plannedEnd != date(4) {
		t.Fatalf("stage dates = %s %s", plannedStart, plannedEnd)
	}
	var woStart, woEnd string
	if err := env.pool.QueryRow(ctx, `SELECT planned_start::text, planned_end::text FROM work_orders WHERE tenant_id=$1 AND id=$2`,
		tenantID, orderID).Scan(&woStart, &woEnd); err != nil {
		t.Fatal(err)
	}
	if woStart != date(0) || woEnd != date(4) {
		t.Fatalf("work order dates = %s %s", woStart, woEnd)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='production.stage_rescheduled'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("audits = %d", audits)
	}
}
