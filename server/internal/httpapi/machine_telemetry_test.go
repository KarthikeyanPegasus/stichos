package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sewio/sewio/internal/scheduler"
)

func TestMachineTelemetryOverviewAlertsAndRollups(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "telemetry@sewio.test", "SuperSecret123", "Telemetry Owner", "Telemetry Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/machines", token, map[string]any{
		"name": "Circular Knitting 1", "machine_type": "knitting",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("machine: %d %s", resp.StatusCode, body)
	}
	var machineOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &machineOut); err != nil {
		t.Fatal(err)
	}
	machineID := machineOut.Data.ID
	resp, body = env.do(t, http.MethodPost, "/api/v1/hardware/devices", token, map[string]any{
		"name": "Knitting PLC", "kind": "machine", "machine_id": machineID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("device: %d %s", resp.StatusCode, body)
	}
	var deviceOut struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &deviceOut); err != nil {
		t.Fatal(err)
	}
	ingest := func(value, status string) {
		resp, body := env.do(t, http.MethodPost, "/api/v1/hardware/ingest/"+deviceOut.Data.Token,
			"", map[string]any{"value": value, "unit": "cpm", "status": status})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("ingest %s: %d %s", value, resp.StatusCode, body)
		}
	}
	ingest("80", "running")
	ingest("95", "running")

	resp, body = env.do(t, http.MethodGet, "/api/v1/machines/telemetry", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"readings_24h":2`) ||
		!strings.Contains(string(body), `"telemetry_state":"running"`) ||
		!strings.Contains(string(body), `"last_value":"95.000000"`) {
		t.Fatalf("overview: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/machines/"+machineID+"/telemetry", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"readings":2`) ||
		!strings.Contains(string(body), `"avg":"87.5`) {
		t.Fatalf("detail: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/machines/"+machineID+"/telemetry-rule", token, map[string]any{
		"min_value": "10", "max_value": "90", "idle_after_minutes": 30, "enabled": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rule: %d %s", resp.StatusCode, body)
	}

	worker := scheduler.NewMachineTelemetryWorker(env.pool)
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("telemetry worker: %v", err)
	}
	var rollups, alerts int
	if err := env.pool.QueryRow(ctx, `
		SELECT readings FROM machine_telemetry_daily WHERE tenant_id=$1 AND machine_id=$2 AND day=CURRENT_DATE`,
		tenantID, machineID).Scan(&rollups); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM alert_events WHERE tenant_id=$1 AND rule_key='machine_telemetry'
		  AND payload->>'machine_id'=$2`, tenantID, machineID).Scan(&alerts); err != nil {
		t.Fatal(err)
	}
	if rollups != 2 || alerts != 1 {
		t.Fatalf("rollups=%d alerts=%d", rollups, alerts)
	}
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("telemetry worker rerun: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM alert_events WHERE tenant_id=$1 AND rule_key='machine_telemetry'
		  AND payload->>'machine_id'=$2`, tenantID, machineID).Scan(&alerts); err != nil {
		t.Fatal(err)
	}
	if alerts != 1 {
		t.Fatalf("telemetry alerts duplicated = %d", alerts)
	}
}
