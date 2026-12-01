package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestWorkforceAndMachines(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "hr@sewio.test", "SuperSecret123", "HR Owner", "HR Works")
	token := registered.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/workers", token, map[string]any{
		"name": "Mohan Kumar", "phone": "+919000000002", "employment_type": "permanent",
		"wage_type": "piece_rate", "rate": "12.50", "joining_date": time.Now().AddDate(-1, 0, 0).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("worker: %d %s", resp.StatusCode, body)
	}
	var workerOut struct {
		Data worker `json:"data"`
	}
	_ = json.Unmarshal(body, &workerOut)
	if workerOut.Data.WorkerCode != "WKR-0001" {
		t.Fatalf("worker code = %q", workerOut.Data.WorkerCode)
	}

	date := time.Now().Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/attendance", token, map[string]any{
		"worker_id": workerOut.Data.ID, "attendance_date": date, "status": "present", "hours": "8",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("attendance: %d %s", resp.StatusCode, body)
	}
	// Upsert same worker/date updates the row.
	resp, body = env.do(t, http.MethodPost, "/api/v1/attendance", token, map[string]any{
		"worker_id": workerOut.Data.ID, "attendance_date": date, "status": "present", "hours": "9", "overtime_hours": "1",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("attendance upsert: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/attendance?date="+date, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"hours":"9.00"`) {
		t.Fatalf("attendance list: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/machines", token, map[string]any{
		"name": "Circular Knitting Machine", "machine_type": "knitting",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("machine: %d %s", resp.StatusCode, body)
	}
	var machineOut struct {
		Data machine `json:"data"`
	}
	_ = json.Unmarshal(body, &machineOut)
	if machineOut.Data.MachineCode != "MCH-0001" || machineOut.Data.Status != "available" {
		t.Fatalf("unexpected machine: %+v", machineOut.Data)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/machines/"+machineOut.Data.ID+"/downtime", token, map[string]any{
		"category": "breakdown", "reason": "Needle broken",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("downtime: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/machines/"+machineOut.Data.ID, token, nil)
	if !strings.Contains(string(body), `"status":"breakdown"`) {
		t.Fatalf("machine should be in breakdown: %s", body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/maintenance-schedules", token, map[string]any{
		"machine_id": machineOut.Data.ID, "frequency_days": 30,
		"next_due": time.Now().AddDate(0, 0, 3).Format("2006-01-02"), "checklist": "Oil and needles",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("maintenance schedule: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/maintenance/due", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), machineOut.Data.ID) {
		t.Fatalf("maintenance due: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/maintenance-records", token, map[string]any{
		"machine_id": machineOut.Data.ID, "maintenance_date": date,
		"technician": "Service Co", "work_performed": "Replaced needles and oiled", "cost": "1200",
		"next_due": time.Now().AddDate(0, 0, 30).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("maintenance record: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/machines/"+machineOut.Data.ID, token, nil)
	if !strings.Contains(string(body), `"status":"available"`) {
		t.Fatalf("machine should return available: %s", body)
	}
}
