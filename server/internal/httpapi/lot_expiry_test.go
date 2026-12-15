package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestLotExpiryAlertsAndFEFOIssue(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "expiry@sewio.test", "SuperSecret123", "Expiry Owner", "Expiry Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var materialID, locationID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO materials (tenant_id, code, name, tracking_mode) VALUES ($1,'MAT-EXP','Dye chemical','lot') RETURNING id`,
		tenantID).Scan(&materialID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO warehouses (tenant_id, code, name, status) VALUES ($1,'EXP','Expiry store','active') RETURNING id`,
		tenantID).Scan(&locationID); err != nil {
		t.Fatal(err)
	}
	var dbToday time.Time
	if err := env.pool.QueryRow(ctx, `SELECT CURRENT_DATE`).Scan(&dbToday); err != nil {
		t.Fatal(err)
	}
	date := func(days int) string { return dbToday.AddDate(0, 0, days).Format("2006-01-02") }

	resp, body := env.do(t, http.MethodPost, "/api/v1/lots", token, map[string]any{
		"material_id": materialID, "lot_number": "LOT-EARLY", "received_date": date(-10),
		"expiry_date": date(5), "quality_status": "good",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("lot early: %d %s", resp.StatusCode, body)
	}
	var early struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &early)
	resp, body = env.do(t, http.MethodPost, "/api/v1/lots", token, map[string]any{
		"material_id": materialID, "lot_number": "LOT-LATE", "received_date": date(-2),
		"expiry_date": date(60), "quality_status": "good",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("lot late: %d %s", resp.StatusCode, body)
	}
	var late struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &late)
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO inventory_balances (tenant_id, material_id, location_id, lot_id, on_hand_quantity, reserved_quantity)
		VALUES ($1,$2,$3,$4,10,0), ($1,$2,$3,$5,10,0)`,
		tenantID, materialID, locationID, early.Data.ID, late.Data.ID); err != nil {
		t.Fatal(err)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/lots?material_id="+materialID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"expiry_status":"expiring"`) ||
		!strings.Contains(string(body), `"lot_number":"LOT-EARLY"`) {
		t.Fatalf("lots: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/inventory/expiry-alerts?days=30", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "LOT-EARLY") ||
		strings.Contains(string(body), "LOT-LATE") || !strings.Contains(string(body), `"days_left":5`) {
		t.Fatalf("alerts: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/inventory/fefo?material_id="+materialID+"&location_id="+locationID+"&quantity=15", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"fully_fulfilled":true`) ||
		!strings.Contains(string(body), `"fulfilled_quantity":"15.000000"`) {
		t.Fatalf("fefo preview: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/inventory/fefo-issue", token, map[string]any{
		"material_id": materialID, "location_id": locationID, "quantity": "15", "notes": "FEFO batch issue",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("fefo issue: %d %s", resp.StatusCode, body)
	}
	var earlyQty, lateQty string
	if err := env.pool.QueryRow(ctx, `SELECT on_hand_quantity::text FROM inventory_balances WHERE tenant_id=$1 AND lot_id=$2`,
		tenantID, early.Data.ID).Scan(&earlyQty); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT on_hand_quantity::text FROM inventory_balances WHERE tenant_id=$1 AND lot_id=$2`,
		tenantID, late.Data.ID).Scan(&lateQty); err != nil {
		t.Fatal(err)
	}
	if earlyQty != "0.000000" || lateQty != "5.000000" {
		t.Fatalf("balances early=%s late=%s", earlyQty, lateQty)
	}
	var lines, audits int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM inventory_transaction_lines l
		JOIN inventory_transactions t ON t.tenant_id=l.tenant_id AND t.id=l.transaction_id
		WHERE t.tenant_id=$1 AND t.source_document_type='fefo_issue'`, tenantID).Scan(&lines); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='inventory.fefo_issued'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if lines != 2 || audits != 1 {
		t.Fatalf("lines=%d audits=%d", lines, audits)
	}
	// An expired lot is flagged as expired.
	resp, body = env.do(t, http.MethodPost, "/api/v1/lots", token, map[string]any{
		"material_id": materialID, "lot_number": "LOT-EXPIRED", "expiry_date": date(-1),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expired lot: %d %s", resp.StatusCode, body)
	}
	var expired struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &expired)
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO inventory_balances (tenant_id, material_id, location_id, lot_id, on_hand_quantity, reserved_quantity)
		VALUES ($1,$2,$3,$4,3,0)`, tenantID, materialID, locationID, expired.Data.ID); err != nil {
		t.Fatal(err)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/inventory/expiry-alerts?days=30", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"expired"`) {
		t.Fatalf("expired alert: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/lots/"+expired.Data.ID, token, map[string]any{"quality_status": "rejected"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update lot: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/inventory/fefo?material_id="+materialID+"&location_id="+locationID+"&quantity=1", token, nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), "LOT-EXPIRED") {
		t.Fatalf("rejected lot in fefo: %d %s", resp.StatusCode, body)
	}
}
