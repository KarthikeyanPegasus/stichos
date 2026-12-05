package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestProductionPlanVsActualReport(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "plan@sewio.test", "SuperSecret123", "Plan Owner", "Plan Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var productID, workerID, machineID, orderID, stageID string
	if err := env.pool.QueryRow(ctx, `INSERT INTO products (tenant_id, sku, name, product_type) VALUES ($1,'PRD-PLAN','Planned shirt','goods') RETURNING id`,
		tenantID).Scan(&productID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO workers (tenant_id, worker_code, name, wage_type) VALUES ($1,'W-PLAN','Plan Worker','monthly') RETURNING id`,
		tenantID).Scan(&workerID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO machines (tenant_id, machine_code, name, status) VALUES ($1,'M-PLAN','Plan Machine','available') RETURNING id`,
		tenantID).Scan(&machineID); err != nil {
		t.Fatal(err)
	}
	today := time.Now()
	date := func(days int) string { return today.AddDate(0, 0, days).Format("2006-01-02") }
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO work_orders (tenant_id, work_order_number, description, product_id, target_quantity,
		  planned_start, planned_end, status)
		VALUES ($1,'WO-PLAN-1','Plan shirt order',$2,100,$3,$4,'released') RETURNING id`,
		tenantID, productID, date(-2), date(2)).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO work_order_stages (tenant_id, work_order_id, stage_code, name, sequence,
		  planned_quantity, planned_start, planned_end, assigned_worker_id, status)
		VALUES ($1,$2,'STITCH','Stitching',1,100,$3,$4,$5,'in_progress') RETURNING id`,
		tenantID, orderID, date(-2), date(2), workerID).Scan(&stageID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO production_entries (tenant_id, entry_number, work_order_id, work_order_stage_id,
		  production_date, worker_id, machine_id, input_quantity, good_quantity, reject_quantity,
		  rework_quantity, hours_worked, status)
		VALUES ($1,'PE-PLAN-1',$2,$3,$4,$5,$6,100,80,5,5,8,'posted')`,
		tenantID, orderID, stageID, date(0), workerID, machineID); err != nil {
		t.Fatal(err)
	}
	for _, group := range []string{"stage", "product", "worker", "machine"} {
		resp, body := env.do(t, http.MethodGet,
			"/api/v1/reports/plan-actual?from="+date(-30)+"&to="+date(0)+"&group_by="+group, token, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s report: %d %s", group, resp.StatusCode, body)
		}
		var out struct {
			Data struct {
				GroupBy string `json:"group_by"`
				Rows    []struct {
					Label      string `json:"label"`
					Planned    string `json:"planned"`
					Actual     string `json:"actual"`
					Variance   string `json:"variance"`
					Attainment string `json:"attainment_percent"`
					Reject     string `json:"reject"`
				} `json:"rows"`
				TotalPlanned string `json:"total_planned"`
				TotalActual  string `json:"total_actual"`
				Attainment   string `json:"attainment_percent"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("%s decode: %v", group, err)
		}
		if out.Data.GroupBy != group || len(out.Data.Rows) != 1 {
			t.Fatalf("%s rows: %s", group, body)
		}
		row := out.Data.Rows[0]
		if row.Planned != "100.00" || row.Actual != "80.00" || row.Variance != "-20.00" ||
			row.Attainment != "80.00" || row.Reject != "5.00" ||
			out.Data.TotalPlanned != "100.00" || out.Data.TotalActual != "80.00" ||
			out.Data.Attainment != "80.00" {
			t.Fatalf("%s row: %+v totals %+v", group, row, out.Data)
		}
	}
	// Unknown grouping falls back to stage.
	resp, body := env.do(t, http.MethodGet, "/api/v1/reports/plan-actual?from="+date(-30)+"&to="+date(0)+"&group_by=nope", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"group_by":"stage"`) {
		t.Fatalf("fallback: %d %s", resp.StatusCode, body)
	}
}
