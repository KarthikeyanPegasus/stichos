package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSupplierScorecardsOTIFRejectionAndPriceTrend(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "scorecard@sewio.test", "SuperSecret123", "Score Owner", "Score Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var supplierID, materialID, locationID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO suppliers (tenant_id, code, name) VALUES ($1,'SUP-SCORE','Score Supplier') RETURNING id`,
		tenantID).Scan(&supplierID); err != nil {
		t.Fatalf("supplier: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO materials (tenant_id, code, name, standard_cost) VALUES ($1,'MAT-SCORE','Score yarn',100) RETURNING id`,
		tenantID).Scan(&materialID); err != nil {
		t.Fatalf("material: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO warehouses (tenant_id, code, name, status) VALUES ($1,'SCORE','Score store','active') RETURNING id`,
		tenantID).Scan(&locationID); err != nil {
		t.Fatalf("warehouse: %v", err)
	}
	today := time.Now()
	date := func(days int) string { return today.AddDate(0, 0, days).Format("2006-01-02") }

	// Current order is late (expected -5, received -2) and short (90 of 100).
	var poID, lineID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO purchase_orders (tenant_id, po_number, supplier_id, order_date, expected_date, status, subtotal, grand_total)
		VALUES ($1,'PO-SCORE-1',$2,$3,$4,'received',10000,10000) RETURNING id`,
		tenantID, supplierID, date(-10), date(-5)).Scan(&poID); err != nil {
		t.Fatalf("po: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO purchase_order_lines (tenant_id, purchase_order_id, material_id, description,
		  quantity, received_quantity, unit_rate, line_subtotal, tax_amount, line_total)
		VALUES ($1,$2,$3,'Score yarn',100,90,100,10000,0,10000) RETURNING id`,
		tenantID, poID, materialID).Scan(&lineID); err != nil {
		t.Fatalf("po line: %v", err)
	}
	var grnID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO goods_receipts (tenant_id, grn_number, purchase_order_id, supplier_id, received_date, status)
		VALUES ($1,'GRN-SCORE-1',$2,$3,$4,'posted') RETURNING id`,
		tenantID, poID, supplierID, date(-2)).Scan(&grnID); err != nil {
		t.Fatalf("grn: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO goods_receipt_lines (tenant_id, goods_receipt_id, purchase_order_line_id, material_id,
		  location_id, received_quantity, accepted_quantity, rejected_quantity, unit_cost)
		VALUES ($1,$2,$3,$4,$5,100,90,10,110)`, tenantID, grnID, lineID, materialID, locationID); err != nil {
		t.Fatalf("grn line: %v", err)
	}
	// A prior-period receipt at a lower price establishes the trend.
	var oldPO, oldLine, oldGRN string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO purchase_orders (tenant_id, po_number, supplier_id, order_date, expected_date, status, subtotal, grand_total)
		VALUES ($1,'PO-SCORE-0',$2,$3,$4,'received',4500,4500) RETURNING id`,
		tenantID, supplierID, date(-50), date(-45)).Scan(&oldPO); err != nil {
		t.Fatalf("old po: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO purchase_order_lines (tenant_id, purchase_order_id, material_id, description,
		  quantity, received_quantity, unit_rate, line_subtotal, tax_amount, line_total)
		VALUES ($1,$2,$3,'Score yarn',50,50,90,4500,0,4500) RETURNING id`,
		tenantID, oldPO, materialID).Scan(&oldLine); err != nil {
		t.Fatalf("old line: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO goods_receipts (tenant_id, grn_number, purchase_order_id, supplier_id, received_date, status)
		VALUES ($1,'GRN-SCORE-0',$2,$3,$4,'posted') RETURNING id`,
		tenantID, oldPO, supplierID, date(-45)).Scan(&oldGRN); err != nil {
		t.Fatalf("old grn: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO goods_receipt_lines (tenant_id, goods_receipt_id, purchase_order_line_id, material_id,
		  location_id, received_quantity, accepted_quantity, rejected_quantity, unit_cost)
		VALUES ($1,$2,$3,$4,$5,50,50,0,90)`, tenantID, oldGRN, oldLine, materialID, locationID); err != nil {
		t.Fatalf("old grn line: %v", err)
	}
	// An open approved order contributes to exposure.
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO purchase_orders (tenant_id, po_number, supplier_id, order_date, expected_date, status, subtotal, grand_total)
		VALUES ($1,'PO-SCORE-2',$2,$3,$4,'approved',2000,2000)`,
		tenantID, supplierID, date(-1), date(5)); err != nil {
		t.Fatalf("open po: %v", err)
	}

	resp, body := env.do(t, http.MethodGet,
		"/api/v1/reports/supplier-scorecards?from="+date(-30)+"&to="+date(0), token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("scorecards: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data struct {
			Suppliers []struct {
				Name          string `json:"name"`
				Orders        int    `json:"orders"`
				OTIFPercent   string `json:"otif_percent"`
				RejectionPct  string `json:"rejection_percent"`
				CurrentPrice  string `json:"current_price"`
				PreviousPrice string `json:"previous_price"`
				PriceChange   string `json:"price_change_percent"`
				OpenOrders    int    `json:"open_orders"`
				OpenValue     string `json:"open_value"`
				Grade         string `json:"grade"`
				Monthly       []struct {
					Month    string `json:"month"`
					AvgPrice string `json:"avg_price"`
				} `json:"monthly_prices"`
			} `json:"suppliers"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &out)
	if len(out.Data.Suppliers) != 1 {
		t.Fatalf("suppliers: %s", body)
	}
	row := out.Data.Suppliers[0]
	if row.Name != "Score Supplier" || row.Orders != 1 || row.OTIFPercent != "0.00" ||
		row.RejectionPct != "10.00" || row.CurrentPrice != "110.00" ||
		row.PreviousPrice != "90.00" || row.PriceChange != "22.22" ||
		row.OpenOrders != 1 || row.OpenValue != "2000.00" || row.Grade != "D" {
		t.Fatalf("scorecard: %+v", row)
	}
	if len(row.Monthly) != 1 || row.Monthly[0].AvgPrice != "110.00" {
		t.Fatalf("monthly: %+v", row.Monthly)
	}
	if !strings.Contains(string(body), `"score":`) {
		t.Fatalf("score missing: %s", body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/supplier-scorecards?from=bad&to="+date(0), token, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("bad range: %d %s", resp.StatusCode, body)
	}
}
