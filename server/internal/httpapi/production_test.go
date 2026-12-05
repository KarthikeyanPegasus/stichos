package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestProductionWorkOrderFlow(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "production@sewio.test", "SuperSecret123", "Production Owner", "Production Works")
	token := registered.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/production/routes", token, map[string]any{
		"name": "Knit and finish",
		"stages": []map[string]any{
			{"name": "Knitting", "stage_code": "KNIT", "sequence": 1, "qc_required": true},
			{"name": "Finishing", "stage_code": "FIN", "sequence": 2},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("route: %d %s", resp.StatusCode, body)
	}
	var routeOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &routeOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/production/routes", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"KNIT"`) {
		t.Fatalf("list routes: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders", token, map[string]any{
		"description":     "100 cotton rolls",
		"target_quantity": "100",
		"route_id":        routeOut.Data.ID,
		"planned_start":   time.Now().Format("2006-01-02"),
		"planned_end":     time.Now().AddDate(0, 0, 5).Format("2006-01-02"),
		"priority":        "high",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("work order: %d %s", resp.StatusCode, body)
	}
	var woOut struct {
		Data workOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &woOut)
	wo := woOut.Data
	if wo.Status != "draft" || len(wo.Stages) != 2 || wo.WorkOrderNumber != "WO-00001" {
		t.Fatalf("unexpected WO: %+v", wo)
	}
	for _, action := range []string{"release", "start"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders/"+wo.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("WO %s: %d %s", action, resp.StatusCode, body)
		}
	}

	knitStage := wo.Stages[0].ID
	resp, body = env.do(t, http.MethodPost, "/api/v1/production-entries", token, map[string]any{
		"work_order_id": wo.ID, "work_order_stage_id": knitStage,
		"production_date": time.Now().Format("2006-01-02"),
		"input_quantity":  "100", "good_quantity": "40", "reject_quantity": "2", "rework_quantity": "1",
		"hours_worked": "6",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("production entry: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/work-orders/"+wo.ID, token, nil)
	if !strings.Contains(string(body), `"status":"partially_completed"`) {
		t.Fatalf("WO should be partially completed: %s", body)
	}
	if !strings.Contains(string(body), `"good_quantity":"40.000000"`) {
		t.Fatalf("stage good quantity not updated: %s", body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/production-entries", token, map[string]any{
		"work_order_id": wo.ID, "work_order_stage_id": wo.Stages[1].ID,
		"production_date": time.Now().Format("2006-01-02"),
		"input_quantity":  "60", "good_quantity": "60",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("second entry: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/work-orders/"+wo.ID, token, nil)
	var final struct {
		Data workOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &final)
	if final.Data.Status != "completed" || !decimal.RequireFromString(final.Data.CompletedQuantity).Equal(decimal.RequireFromString("100")) {
		t.Fatalf("final WO: %+v", final.Data)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/production/daily-summary", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"good":"100.000000"`) {
		t.Fatalf("daily summary: %d %s", resp.StatusCode, body)
	}

	// Copy the current production day onto tomorrow.
	tomorrow := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/production-entries/copy-previous-day", token, map[string]any{
		"production_date": tomorrow,
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"copied":2`) {
		t.Fatalf("copy previous day: %d %s", resp.StatusCode, body)
	}
	var copiedRows int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM production_entries WHERE tenant_id=$1 AND production_date=$2`,
		registered.Data.ActiveTenant.ID, tomorrow).Scan(&copiedRows); err != nil {
		t.Fatalf("copied rows: %v", err)
	}
	if copiedRows != 2 {
		t.Fatalf("copied rows = %d, want 2", copiedRows)
	}

	// Over-input is rejected.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/production-entries", token, map[string]any{
		"work_order_id": wo.ID, "production_date": time.Now().Format("2006-01-02"),
		"input_quantity": "5", "good_quantity": "6",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("over-input status = %d, want 422", resp.StatusCode)
	}

	// Cross-tenant isolation.
	other := env.register(t, "other-production@sewio.test", "SuperSecret123", "Other", "Other Works")
	resp, _ = env.do(t, http.MethodGet, "/api/v1/work-orders/"+wo.ID, other.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-tenant WO status = %d, want 404", resp.StatusCode)
	}
}

func TestStageHandoffAndWIPAgeing(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "wip@sewio.test", "SuperSecret123", "WIP Owner", "WIP Works")
	token := registered.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/production/routes", token, map[string]any{
		"name": "Two stage", "stages": []map[string]any{
			{"name": "Cutting", "sequence": 1}, {"name": "Stitching", "sequence": 2},
		},
	})
	var routeOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &routeOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders", token, map[string]any{
		"description": "Handoff test", "target_quantity": "100", "route_id": routeOut.Data.ID,
	})
	var woOut struct {
		Data workOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &woOut)
	wo := woOut.Data
	for _, action := range []string{"release", "start"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders/"+wo.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", action, resp.StatusCode, body)
		}
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/production-entries", token, map[string]any{
		"work_order_id": wo.ID, "work_order_stage_id": wo.Stages[0].ID,
		"production_date": time.Now().Format("2006-01-02"), "input_quantity": "100", "good_quantity": "60",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("entry: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders/"+wo.ID+"/stage-handoffs", token, map[string]any{
		"from_stage_id": wo.Stages[0].ID, "to_stage_id": wo.Stages[1].ID,
		"quantity": "60", "notes": "moved to stitching",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("handoff: %d %s", resp.StatusCode, body)
	}
	// Over-handoff beyond the remaining good output is rejected.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/work-orders/"+wo.ID+"/stage-handoffs", token, map[string]any{
		"from_stage_id": wo.Stages[0].ID, "to_stage_id": wo.Stages[1].ID, "quantity": "41",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("over-handoff status = %d, want 422", resp.StatusCode)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/work-orders/"+wo.ID+"/stage-handoffs", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"quantity":"60.000000"`) {
		t.Fatalf("handoff list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/production/wip-ageing", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"stage_name":"Stitching"`) {
		t.Fatalf("wip: %d %s", resp.StatusCode, body)
	}
	var wip struct {
		Data []wipRow `json:"data"`
		Meta struct {
			TotalWIP string `json:"total_wip"`
		} `json:"meta"`
	}
	_ = json.Unmarshal(body, &wip)
	if len(wip.Data) != 2 || !decimal.RequireFromString(wip.Meta.TotalWIP).Equal(decimal.RequireFromString("100")) {
		t.Fatalf("unexpected WIP: %+v meta=%+v", wip.Data, wip.Meta)
	}
}

func TestShiftAndMachineProductionEntry(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "shift-production@sewio.test", "SuperSecret123", "Shift Owner", "Shift Works")
	token := registered.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/settings/shifts", token, map[string]any{
		"name": "Shift A", "start_time": "09:00", "end_time": "18:00",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create shift: %d %s", resp.StatusCode, body)
	}
	var shiftOut struct {
		Data tenantShift `json:"data"`
	}
	_ = json.Unmarshal(body, &shiftOut)
	if shiftOut.Data.StartTime != "09:00" || shiftOut.Data.EndTime != "18:00" {
		t.Fatalf("unexpected shift: %+v", shiftOut.Data)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/shifts", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"Shift A"`) {
		t.Fatalf("list shifts: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/machines", token, map[string]any{
		"name": "Circular knitter", "machine_type": "knitting",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create machine: %d %s", resp.StatusCode, body)
	}
	var machineOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &machineOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders", token, map[string]any{
		"description":     "Shift production run",
		"target_quantity": "10",
		"planned_start":   time.Now().Format("2006-01-02"),
		"planned_end":     time.Now().AddDate(0, 0, 3).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("work order: %d %s", resp.StatusCode, body)
	}
	var woOut struct {
		Data workOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &woOut)
	for _, action := range []string{"release", "start"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders/"+woOut.Data.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("work order %s: %d %s", action, resp.StatusCode, body)
		}
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/production-entries", token, map[string]any{
		"work_order_id": woOut.Data.ID, "machine_id": machineOut.Data.ID,
		"shift_id": shiftOut.Data.ID, "unit": "rolls",
		"production_date": time.Now().Format("2006-01-02"),
		"input_quantity":  "10", "good_quantity": "8", "reject_quantity": "1", "rework_quantity": "1",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("production entry: %d %s", resp.StatusCode, body)
	}
	for _, want := range []string{`"machine_name":"Circular knitter"`, `"shift_name":"Shift A"`, `"unit":"rolls"`} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("production entry missing %s: %s", want, body)
		}
	}

	resp, _ = env.do(t, http.MethodPost, "/api/v1/production-entries", token, map[string]any{
		"work_order_id": woOut.Data.ID, "unit": "metres",
		"production_date": time.Now().Format("2006-01-02"), "good_quantity": "1",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid unit status = %d, want 422", resp.StatusCode)
	}
}

func TestBulkProductionEntriesTransaction(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "bulk@sewio.test", "SuperSecret123", "Bulk Owner", "Bulk Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID

	resp, body := env.do(t, http.MethodPost, "/api/v1/production/routes", token, map[string]any{
		"name": "Bulk route", "stages": []map[string]any{{"name": "Stitching", "stage_code": "ST", "sequence": 1}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("route: %d %s", resp.StatusCode, body)
	}
	var routeOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &routeOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders", token, map[string]any{
		"description": "Bulk order", "target_quantity": "500", "route_id": routeOut.Data.ID,
		"planned_start": time.Now().Format("2006-01-02"),
		"planned_end":   time.Now().AddDate(0, 0, 3).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("work order: %d %s", resp.StatusCode, body)
	}
	var woOut struct {
		Data workOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &woOut)
	for _, action := range []string{"release", "start"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders/"+woOut.Data.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("work order %s: %d %s", action, resp.StatusCode, body)
		}
	}
	stageID := woOut.Data.Stages[0].ID
	date := time.Now().AddDate(0, 0, 2).Format("2006-01-02")

	resp, body = env.do(t, http.MethodPost, "/api/v1/production-entries/bulk", token, map[string]any{
		"entries": []map[string]any{
			{"work_order_id": woOut.Data.ID, "work_order_stage_id": stageID, "production_date": date,
				"input_quantity": "100", "good_quantity": "90", "reject_quantity": "5", "rework_quantity": "5", "hours_worked": "8"},
			{"work_order_id": woOut.Data.ID, "work_order_stage_id": stageID, "production_date": date,
				"input_quantity": "50", "good_quantity": "48", "reject_quantity": "2", "rework_quantity": "0", "hours_worked": "4"},
		},
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"good_quantity":"90.000000"`) {
		t.Fatalf("bulk create: %d %s", resp.StatusCode, body)
	}
	var bulkOut struct {
		Data []productionEntry `json:"data"`
	}
	_ = json.Unmarshal(body, &bulkOut)
	if len(bulkOut.Data) != 2 {
		t.Fatalf("bulk rows = %d, want 2", len(bulkOut.Data))
	}
	var stageGood, entryCount int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM production_entries WHERE tenant_id=$1 AND production_date=$2`,
		tenantID, date).Scan(&entryCount); err != nil {
		t.Fatalf("entry count: %v", err)
	}
	if err := env.pool.QueryRow(t.Context(), `
		SELECT good_quantity FROM work_order_stages WHERE tenant_id=$1 AND id=$2`,
		tenantID, stageID).Scan(&stageGood); err != nil {
		t.Fatalf("stage good: %v", err)
	}
	if entryCount != 2 || stageGood != 138 {
		t.Fatalf("entries=%d stage good=%d", entryCount, stageGood)
	}

	// A validation failure on any row rolls the whole batch back.
	resp, body = env.do(t, http.MethodPost, "/api/v1/production-entries/bulk", token, map[string]any{
		"entries": []map[string]any{
			{"work_order_id": woOut.Data.ID, "work_order_stage_id": stageID, "production_date": date,
				"input_quantity": "10", "good_quantity": "5"},
			{"work_order_id": woOut.Data.ID, "work_order_stage_id": stageID, "production_date": date,
				"input_quantity": "10", "good_quantity": "0"},
		},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "entries[1]") {
		t.Fatalf("bulk rollback: %d %s", resp.StatusCode, body)
	}
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM production_entries WHERE tenant_id=$1 AND production_date=$2`,
		tenantID, date).Scan(&entryCount); err != nil {
		t.Fatalf("entry count after rollback: %v", err)
	}
	if entryCount != 2 {
		t.Fatalf("rollback left %d entries, want 2", entryCount)
	}
}
