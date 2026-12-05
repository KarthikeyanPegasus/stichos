package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestWorkerPortalLoginAssignedWorkAndProduction(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "workerportal@sewio.test", "SuperSecret123", "Worker Owner", "Worker Works")
	token := registered.Data.SessionToken
	tenantID := registered.Data.ActiveTenant.ID
	var slug string
	if err := env.pool.QueryRow(t.Context(), `SELECT slug FROM tenants WHERE id=$1`, tenantID).Scan(&slug); err != nil {
		t.Fatalf("slug: %v", err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/workers", token, map[string]any{
		"name": "Floor Operator", "employment_type": "permanent", "wage_type": "monthly",
		"rate": "1000", "pin": "2468",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("worker: %d %s", resp.StatusCode, body)
	}
	var workerOut struct {
		Data struct {
			ID         string `json:"id"`
			WorkerCode string `json:"worker_code"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &workerOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/production/routes", token, map[string]any{
		"name": "Worker route", "stages": []map[string]any{{"name": "Knitting", "stage_code": "KNIT", "sequence": 1}},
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
		"description": "Worker portal order", "target_quantity": "50", "route_id": routeOut.Data.ID,
		"planned_start": time.Now().Format("2006-01-02"), "planned_end": time.Now().AddDate(0, 0, 2).Format("2006-01-02"),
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
	resp, body = env.do(t, http.MethodPatch, "/api/v1/work-order-stages/"+woOut.Data.Stages[0].ID+"/assign", token, map[string]any{
		"worker_id": workerOut.Data.ID,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("assign stage: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/worker/login", "", map[string]any{
		"tenant_slug": slug, "worker_code": workerOut.Data.WorkerCode, "pin": "2468",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("worker login: %d %s", resp.StatusCode, body)
	}
	workerToken := ""
	for _, cookie := range resp.Cookies() {
		if cookie.Name == workerSessionCookie {
			workerToken = cookie.Value
		}
	}
	if workerToken == "" {
		t.Fatal("worker session cookie missing")
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/worker/work", workerToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), woOut.Data.WorkOrderNumber) {
		t.Fatalf("worker work: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/worker/production", workerToken, map[string]any{
		"work_order_id": woOut.Data.ID, "work_order_stage_id": woOut.Data.Stages[0].ID,
		"production_date": time.Now().Format("2006-01-02"), "input_quantity": "20",
		"good_quantity": "18", "reject_quantity": "1", "rework_quantity": "1", "hours_worked": "8",
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), "20.000000") {
		t.Fatalf("worker production: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/worker/logout", workerToken, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("worker logout: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/worker/work", workerToken, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("worker session after logout = %d, want 401", resp.StatusCode)
	}
}
