package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestLandedCostAllocationByValueAndQuantity(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "landed@sewio.test", "SuperSecret123", "Landed Owner", "Landed Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var supplierID, materialA, materialB, locationID, poID, grnID string
	if err := env.pool.QueryRow(ctx, `INSERT INTO suppliers (tenant_id, code, name) VALUES ($1,'SUP-LC','Landed Supplier') RETURNING id`, tenantID).Scan(&supplierID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO materials (tenant_id, code, name, standard_cost) VALUES ($1,'MAT-LA','Material A',10) RETURNING id`, tenantID).Scan(&materialA); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO materials (tenant_id, code, name, standard_cost) VALUES ($1,'MAT-LB','Material B',20) RETURNING id`, tenantID).Scan(&materialB); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO warehouses (tenant_id, code, name, status) VALUES ($1,'LC','Landed store','active') RETURNING id`, tenantID).Scan(&locationID); err != nil {
		t.Fatal(err)
	}
	today := time.Now().Format("2006-01-02")
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO purchase_orders (tenant_id, po_number, supplier_id, order_date, expected_date, status, subtotal, grand_total)
		VALUES ($1,'PO-LC-1',$2,$3,$3,'received',2000,2000) RETURNING id`, tenantID, supplierID, today).Scan(&poID); err != nil {
		t.Fatal(err)
	}
	var lineA, lineB string
	for code, material := range map[string]string{"A": materialA, "B": materialB} {
		description := "Material " + code
		var lineID string
		qty := 100
		rate := 10
		if code == "B" {
			qty, rate = 50, 20
		}
		if err := env.pool.QueryRow(ctx, `
			INSERT INTO purchase_order_lines (tenant_id, purchase_order_id, material_id, description, quantity,
			  received_quantity, unit_rate, line_subtotal, tax_amount, line_total)
			VALUES ($1,$2,$3,$4,$5,$5,$6,$7,0,$7) RETURNING id`,
			tenantID, poID, material, description, qty, rate, qty*rate).Scan(&lineID); err != nil {
			t.Fatal(err)
		}
		if code == "A" {
			lineA = lineID
		} else {
			lineB = lineID
		}
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO goods_receipts (tenant_id, grn_number, purchase_order_id, supplier_id, received_date, status)
		VALUES ($1,'GRN-LC-1',$2,$3,$4,'posted') RETURNING id`, tenantID, poID, supplierID, today).Scan(&grnID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO goods_receipt_lines (tenant_id, goods_receipt_id, purchase_order_line_id, material_id,
		  location_id, received_quantity, accepted_quantity, rejected_quantity, unit_cost)
		VALUES ($1,$2,$3,$4,$5,100,100,0,10), ($1,$2,$6,$7,$5,50,50,0,20)`,
		tenantID, grnID, lineA, materialA, locationID, lineB, materialB); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/goods-receipts/"+grnID+"/landed-costs", token, map[string]any{
		"entry_date": today, "cost_type": "freight", "amount": "300",
		"allocation_method": "value", "reference": "LR-1",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("freight: %d %s", resp.StatusCode, body)
	}
	var entryOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &entryOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/goods-receipts/"+grnID+"/landed-costs", token, nil)
	if resp.StatusCode != http.StatusOK || strings.Count(string(body), `"allocated_cost":"150.0000"`) != 2 {
		t.Fatalf("value allocation: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/goods-receipts/"+grnID+"/landed-costs", token, map[string]any{
		"entry_date": today, "cost_type": "duty", "amount": "100",
		"allocation_method": "quantity",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("duty: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/goods-receipts/"+grnID+"/landed-costs", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"allocated_cost":"66.6667"`) ||
		!strings.Contains(string(body), `"allocated_cost":"33.3333"`) {
		t.Fatalf("quantity allocation: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/landed-cost?from="+today+"&to="+today, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"total_landed_cost":"400.00"`) ||
		!strings.Contains(string(body), `"landed_cost":"216.67"`) {
		t.Fatalf("report: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/landed-costs/"+entryOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/goods-receipts/"+grnID+"/landed-costs", token, map[string]any{
		"entry_date": today, "cost_type": "nope", "amount": "10", "allocation_method": "value",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("bad type: %d %s", resp.StatusCode, body)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='procurement.landed_cost_added'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 2 {
		t.Fatalf("audits = %d", audits)
	}
}
