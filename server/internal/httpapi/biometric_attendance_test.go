package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestBiometricAttendanceDeviceAndImport(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "biometric@sewio.test", "SuperSecret123", "Bio Owner", "Bio Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	if _, err := env.pool.Exec(ctx, `
		INSERT INTO workers (tenant_id, worker_code, name, biometric_id, wage_type)
		VALUES ($1,'W-001','Biometric Worker','EMP-1','monthly')`, tenantID); err != nil {
		t.Fatal(err)
	}
	resp, body := env.do(t, http.MethodPost, "/api/v1/attendance/devices", token, map[string]any{
		"name": "Gate reader", "identifier": "GATE-1",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("device: %d %s", resp.StatusCode, body)
	}
	var deviceOut struct {
		Data struct {
			ID    string `json:"id"`
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &deviceOut)
	if deviceOut.Data.Token == "" {
		t.Fatalf("device token: %s", body)
	}
	hook := "/api/v1/webhooks/attendance/" + deviceOut.Data.Token
	resp, body = env.do(t, http.MethodPost, hook, "", map[string]any{
		"punches": []map[string]string{
			{"external_user_id": "EMP-1", "punch_time": "2026-12-01T09:00:00Z", "direction": "in"},
			{"external_user_id": "EMP-1", "punch_time": "2026-12-01T18:00:00Z", "direction": "out"},
			{"external_user_id": "UNKNOWN", "punch_time": "2026-12-01T10:00:00Z"},
		},
	})
	if resp.StatusCode != http.StatusAccepted || !strings.Contains(string(body), `"imported":2`) ||
		!strings.Contains(string(body), `"failed":1`) {
		t.Fatalf("webhook: %d %s", resp.StatusCode, body)
	}
	var hours, overtime, status string
	if err := env.pool.QueryRow(ctx, `
		SELECT hours::text, overtime_hours::text, status FROM worker_attendance
		WHERE tenant_id=$1 AND attendance_date='2026-12-01'`, tenantID).Scan(&hours, &overtime, &status); err != nil {
		t.Fatal(err)
	}
	if hours != "9.00" || overtime != "1.00" || status != "present" {
		t.Fatalf("attendance hours=%s overtime=%s status=%s", hours, overtime, status)
	}
	// Replaying the same punches is idempotent.
	resp, body = env.do(t, http.MethodPost, hook, "", map[string]any{
		"punches": []map[string]string{
			{"external_user_id": "EMP-1", "punch_time": "2026-12-01T09:00:00Z", "direction": "in"},
			{"external_user_id": "EMP-1", "punch_time": "2026-12-01T18:00:00Z", "direction": "out"},
		},
	})
	if resp.StatusCode != http.StatusAccepted || !strings.Contains(string(body), `"imported":0`) ||
		!strings.Contains(string(body), `"skipped":2`) {
		t.Fatalf("replay: %d %s", resp.StatusCode, body)
	}

	// CSV import by worker code creates a half day from a short shift.
	resp, body = env.do(t, http.MethodPost, "/api/v1/attendance/import", token, map[string]any{
		"csv": "biometric_id,punch_time,direction\nW-001,2026-12-02 09:00:00,in\nW-001,2026-12-02 13:00:00,out\n",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"imported":2`) {
		t.Fatalf("csv import: %d %s", resp.StatusCode, body)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT hours::text, status FROM worker_attendance
		WHERE tenant_id=$1 AND attendance_date='2026-12-02'`, tenantID).Scan(&hours, &status); err != nil {
		t.Fatal(err)
	}
	if hours != "4.00" || status != "half_day" {
		t.Fatalf("half day hours=%s status=%s", hours, status)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/attendance/devices", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Gate reader") ||
		!strings.Contains(string(body), `"last_seen_at":"`) {
		t.Fatalf("devices: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/attendance/devices/"+deviceOut.Data.ID+"/rotate-token", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rotate: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodPost, hook, "", map[string]any{
		"external_user_id": "EMP-1", "punch_time": "2026-12-03T09:00:00Z",
	})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("old token = %d", resp.StatusCode)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='attendance.device_imported'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits < 3 {
		t.Fatalf("audits = %d", audits)
	}
}
