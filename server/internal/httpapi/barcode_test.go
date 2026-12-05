package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestBarcodeLookupLabelsAndScanIssue(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "barcode@sewio.test", "SuperSecret123", "Barcode Owner", "Barcode Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var materialID, locationID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO materials (tenant_id, code, name, barcode, standard_cost)
		VALUES ($1,'MAT-BC','Scanned yarn','8901234567890',100) RETURNING id::text`, tenantID).Scan(&materialID); err != nil {
		t.Fatalf("material: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO warehouses (tenant_id, code, name, status)
		VALUES ($1,'MAIN','Main store','active') RETURNING id::text`, tenantID).Scan(&locationID); err != nil {
		t.Fatalf("location: %v", err)
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/barcode/8901234567890", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Scanned yarn") ||
		!strings.Contains(string(body), `"type":"material"`) {
		t.Fatalf("barcode lookup: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/barcode/MAT-BC", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), materialID) {
		t.Fatalf("code lookup: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/receipts", token, map[string]any{
		"material_id": materialID, "location_id": locationID, "quantity": "10", "unit_cost": "100",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("receipt: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/scan-issue", token, map[string]any{
		"barcode": "8901234567890", "location_id": locationID, "quantity": "4",
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), "Scanned yarn") ||
		!strings.Contains(string(body), `"transaction_number":"TXN-`) {
		t.Fatalf("scan issue: %d %s", resp.StatusCode, body)
	}
	var onHand string
	if err := env.pool.QueryRow(ctx, `
		SELECT on_hand_quantity::text FROM inventory_balances
		WHERE tenant_id=$1 AND material_id=$2`, tenantID, materialID).Scan(&onHand); err != nil {
		t.Fatalf("balance: %v", err)
	}
	if onHand != "6.000000" {
		t.Fatalf("on hand = %s, want 6", onHand)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/barcodes/labels?type=material&ids="+materialID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("labels: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/scan-issue", token, map[string]any{
		"barcode": "UNKNOWN", "location_id": locationID, "quantity": "1",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "NOT_FOUND") {
		t.Fatalf("unknown barcode: %d %s", resp.StatusCode, body)
	}
	_ = json.Marshal
}
