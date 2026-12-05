package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestHardwareDevicesAndReadings(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "hardware@sewio.test", "SuperSecret123", "Hardware Owner", "Hardware Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var machineID, materialID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO machines (tenant_id, machine_code, name, status)
		VALUES ($1,'MC-HW','Knitting machine 1','available') RETURNING id`, tenantID).Scan(&machineID); err != nil {
		t.Fatalf("machine: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO materials (tenant_id, code, name, barcode, standard_cost)
		VALUES ($1,'MAT-HW','Cotton yarn','8901234567890',100) RETURNING id`, tenantID).Scan(&materialID); err != nil {
		t.Fatalf("material: %v", err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/hardware/devices", token, map[string]any{
		"name": "Packing scanner", "kind": "barcode_scanner",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("scanner: %d %s", resp.StatusCode, body)
	}
	var scannerOut struct {
		Data struct {
			ID    string `json:"id"`
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &scannerOut)
	if scannerOut.Data.Token == "" {
		t.Fatalf("missing scanner token: %s", body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/hardware/devices", token, map[string]any{
		"name": "Machine counter", "kind": "machine", "machine_id": machineID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("machine device: %d %s", resp.StatusCode, body)
	}
	var machineOut struct {
		Data struct {
			ID    string `json:"id"`
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &machineOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/hardware/devices", token, map[string]any{
		"name": "Weighbridge 1", "kind": "weighbridge",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("weighbridge: %d %s", resp.StatusCode, body)
	}
	var scaleOut struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &scaleOut)

	// Barcode scanner resolves the material.
	resp, body = env.do(t, http.MethodPost, "/api/v1/hardware/ingest/"+scannerOut.Data.Token, "",
		map[string]any{"barcode": "8901234567890"})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), materialID) {
		t.Fatalf("scanner ingest: %d %s", resp.StatusCode, body)
	}
	// Machine status is reflected on the machine.
	resp, body = env.do(t, http.MethodPost, "/api/v1/hardware/ingest/"+machineOut.Data.Token, "",
		map[string]any{"status": "running", "value": "120"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("machine ingest: %d %s", resp.StatusCode, body)
	}
	var machineStatus string
	if err := env.pool.QueryRow(ctx, `SELECT status FROM machines WHERE tenant_id=$1 AND id=$2`, tenantID, machineID).Scan(&machineStatus); err != nil {
		t.Fatal(err)
	}
	if machineStatus != "in_use" {
		t.Fatalf("machine status = %s", machineStatus)
	}
	// Weighbridge reading requires a value.
	resp, body = env.do(t, http.MethodPost, "/api/v1/hardware/ingest/"+scaleOut.Data.Token, "",
		map[string]any{"barcode": "8901234567890"})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("weighbridge without value: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/hardware/ingest/"+scaleOut.Data.Token, "",
		map[string]any{"value": "23.5", "unit": "kg", "barcode": "8901234567890"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("weighbridge ingest: %d %s", resp.StatusCode, body)
	}
	// Unknown barcode is rejected for scanners.
	resp, body = env.do(t, http.MethodPost, "/api/v1/hardware/ingest/"+scannerOut.Data.Token, "",
		map[string]any{"barcode": "does-not-exist"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "BARCODE_NOT_FOUND") {
		t.Fatalf("bad barcode: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/hardware/readings", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"value":"23.500000"`) ||
		!strings.Contains(string(body), `"status":"running"`) {
		t.Fatalf("readings: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/hardware/devices", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Packing scanner") ||
		!strings.Contains(string(body), "Knitting machine 1") {
		t.Fatalf("devices: %d %s", resp.StatusCode, body)
	}

	// Rotating invalidates the old token.
	resp, body = env.do(t, http.MethodPost, "/api/v1/hardware/devices/"+scannerOut.Data.ID+"/rotate-token", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rotate: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodPost, "/api/v1/hardware/ingest/"+scannerOut.Data.Token, "",
		map[string]any{"barcode": "8901234567890"})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("old token = %d", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodPatch, "/api/v1/hardware/devices/"+machineOut.Data.ID, token,
		map[string]any{"enabled": false})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable device = %d", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodPost, "/api/v1/hardware/ingest/"+machineOut.Data.Token, "",
		map[string]any{"status": "idle"})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("disabled device = %d", resp.StatusCode)
	}
}
