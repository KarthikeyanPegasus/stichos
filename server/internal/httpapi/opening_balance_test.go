package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGuidedOpeningBalances(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "opening@sewio.test", "SuperSecret123", "Opening Owner", "Opening Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	if _, err := env.pool.Exec(ctx, `
		INSERT INTO tenant_locations (tenant_id, code, name, is_default)
		VALUES ($1,'MAIN','Main store',true)`, tenantID); err != nil {
		t.Fatalf("location: %v", err)
	}
	var materialID string
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO materials (tenant_id, code, name, standard_cost)
		VALUES ($1,'MAT-OPEN','Opening yarn',100)`, tenantID); err != nil {
		t.Fatalf("material: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT id::text FROM materials WHERE tenant_id=$1`, tenantID).Scan(&materialID); err != nil {
		t.Fatalf("material id: %v", err)
	}
	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Opening Buyer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/suppliers", token, map[string]any{"name": "Opening Supplier"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("supplier: %d %s", resp.StatusCode, body)
	}
	var supplierOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &supplierOut)

	today := time.Now().Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/opening-balances", token, map[string]any{
		"as_of_date": today, "notes": "Migration from the previous system",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create balance: %d %s", resp.StatusCode, body)
	}
	var balanceOut struct {
		Data openingBalance `json:"data"`
	}
	_ = json.Unmarshal(body, &balanceOut)
	balanceID := balanceOut.Data.ID

	resp, body = env.do(t, http.MethodPost, "/api/v1/opening-balances/"+balanceID+"/lines", token, map[string]any{
		"category": "stock", "material_id": materialID, "quantity": "10", "unit_cost": "100",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("stock line: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/opening-balances/"+balanceID+"/lines", token, map[string]any{
		"category": "receivable", "customer_id": customerOut.Data.ID, "amount": "500",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("receivable line: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/opening-balances/"+balanceID+"/lines", token, map[string]any{
		"category": "payable", "supplier_id": supplierOut.Data.ID, "amount": "300",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("payable line: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/opening-balances/current", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"stock_total":"1000.00"`) ||
		!strings.Contains(string(body), `"receivable_total":"500.00"`) ||
		!strings.Contains(string(body), `"payable_total":"300.00"`) {
		t.Fatalf("totals: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/opening-balances/"+balanceID+"/post", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"posted"`) {
		t.Fatalf("post: %d %s", resp.StatusCode, body)
	}
	var onHand string
	if err := env.pool.QueryRow(ctx, `
		SELECT on_hand_quantity::text FROM inventory_balances WHERE tenant_id=$1 AND material_id=$2`,
		tenantID, materialID).Scan(&onHand); err != nil {
		t.Fatalf("inventory balance: %v", err)
	}
	var txType string
	if err := env.pool.QueryRow(ctx, `
		SELECT transaction_type FROM inventory_transactions WHERE tenant_id=$1
		AND source_document_type='opening_balance' ORDER BY created_at DESC LIMIT 1`, tenantID).Scan(&txType); err != nil {
		t.Fatalf("opening transaction: %v", err)
	}
	if onHand != "10.000000" || txType != "opening" {
		t.Fatalf("on hand=%s tx=%s", onHand, txType)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/opening-balances/"+balanceID+"/post", token, map[string]any{})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "INVALID_TRANSITION") {
		t.Fatalf("repost: %d %s", resp.StatusCode, body)
	}
}
