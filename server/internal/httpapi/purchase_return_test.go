package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPurchaseReturnPostsStockAndDebitNote(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "returns@sewio.test", "SuperSecret123", "Returns Owner", "Returns Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var supplierID, materialID, locationID string
	if err := env.pool.QueryRow(ctx, `INSERT INTO suppliers (tenant_id, code, name) VALUES ($1,'SUP-RET','Return Supplier') RETURNING id`,
		tenantID).Scan(&supplierID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO materials (tenant_id, code, name, standard_cost) VALUES ($1,'MAT-RET','Returned yarn',10) RETURNING id`,
		tenantID).Scan(&materialID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO warehouses (tenant_id, code, name, status) VALUES ($1,'RET','Return store','active') RETURNING id`,
		tenantID).Scan(&locationID); err != nil {
		t.Fatal(err)
	}
	today := time.Now().Format("2006-01-02")
	var poID, poLineID, grnID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO purchase_orders (tenant_id, po_number, supplier_id, order_date, expected_date, status, subtotal, grand_total)
		VALUES ($1,'PO-RET-1',$2,$3,$3,'received',1000,1000) RETURNING id`,
		tenantID, supplierID, today).Scan(&poID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO purchase_order_lines (tenant_id, purchase_order_id, material_id, description, quantity,
		  received_quantity, unit_rate, line_subtotal, tax_amount, line_total)
		VALUES ($1,$2,$3,'Returned yarn',100,100,10,1000,0,1000) RETURNING id`,
		tenantID, poID, materialID).Scan(&poLineID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO goods_receipts (tenant_id, grn_number, purchase_order_id, supplier_id, received_date, status)
		VALUES ($1,'GRN-RET-1',$2,$3,$4,'posted') RETURNING id`,
		tenantID, poID, supplierID, today).Scan(&grnID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO goods_receipt_lines (tenant_id, goods_receipt_id, purchase_order_line_id, material_id,
		  location_id, received_quantity, accepted_quantity, rejected_quantity, unit_cost)
		VALUES ($1,$2,$3,$4,$5,100,100,0,10)`, tenantID, grnID, poLineID, materialID, locationID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO inventory_balances (tenant_id, material_id, location_id, on_hand_quantity, reserved_quantity)
		VALUES ($1,$2,$3,100,0)`, tenantID, materialID, locationID); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/purchase-returns", token, map[string]any{
		"supplier_id": supplierID, "grn_id": grnID, "return_date": today,
		"reason": "Rejected after inspection",
		"lines": []map[string]any{{"material_id": materialID, "location_id": locationID,
			"quantity": "20", "unit_cost": "10", "tax_rate": "5"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create return: %d %s", resp.StatusCode, body)
	}
	var created struct {
		Data struct {
			ID           string `json:"id"`
			ReturnNumber string `json:"return_number"`
			GrandTotal   string `json:"grand_total"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &created)
	if created.Data.GrandTotal != "210.00" || created.Data.ReturnNumber == "" {
		t.Fatalf("created: %s", body)
	}
	// The draft has not moved stock yet.
	var onHand string
	if err := env.pool.QueryRow(ctx, `SELECT on_hand_quantity::text FROM inventory_balances WHERE tenant_id=$1 AND material_id=$2`,
		tenantID, materialID).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if onHand != "100.000000" {
		t.Fatalf("stock after draft = %s", onHand)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-returns/"+created.Data.ID+"/post", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"debit_note_number":"DN-`) {
		t.Fatalf("post return: %d %s", resp.StatusCode, body)
	}
	var debitNoteID string
	if err := env.pool.QueryRow(ctx, `SELECT id FROM supplier_debit_notes WHERE tenant_id=$1 AND return_id=$2`,
		tenantID, created.Data.ID).Scan(&debitNoteID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT on_hand_quantity::text FROM inventory_balances WHERE tenant_id=$1 AND material_id=$2`,
		tenantID, materialID).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if onHand != "80.000000" {
		t.Fatalf("stock after post = %s", onHand)
	}
	var debitAmount, debitStatus, returnStatus string
	var audits, events int
	if err := env.pool.QueryRow(ctx, `SELECT amount::text, status FROM supplier_debit_notes WHERE tenant_id=$1 AND id=$2`,
		tenantID, debitNoteID).Scan(&debitAmount, &debitStatus); err != nil {
		t.Fatal(err)
	}
	if debitAmount != "210.0000" || debitStatus != "open" {
		t.Fatalf("debit note %s %s", debitAmount, debitStatus)
	}
	if err := env.pool.QueryRow(ctx, `SELECT status FROM purchase_returns WHERE tenant_id=$1 AND id=$2`,
		tenantID, created.Data.ID).Scan(&returnStatus); err != nil {
		t.Fatal(err)
	}
	if returnStatus != "posted" {
		t.Fatalf("return status = %s", returnStatus)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='procurement.purchase_return_posted'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE tenant_id=$1 AND event_key='purchase.return_posted'`, tenantID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if audits != 1 || events != 1 {
		t.Fatalf("audits=%d events=%d", audits, events)
	}

	// Apply the debit note to an approved supplier bill.
	var billID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO supplier_bills (tenant_id, bill_number, supplier_id, purchase_order_id, goods_receipt_id,
		  bill_date, due_date, status, currency, subtotal, tax_total, grand_total)
		VALUES ($1,'BILL-RET-1',$2,$3,$4,$5,$5,'approved','INR',500,0,500) RETURNING id`,
		tenantID, supplierID, poID, grnID, today).Scan(&billID); err != nil {
		t.Fatal(err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/supplier-debit-notes/"+debitNoteID+"/apply", token,
		map[string]any{"bill_id": billID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apply note: %d %s", resp.StatusCode, body)
	}
	var credit, billStatus string
	if err := env.pool.QueryRow(ctx, `SELECT credit_total::text, status FROM supplier_bills WHERE tenant_id=$1 AND id=$2`,
		tenantID, billID).Scan(&credit, &billStatus); err != nil {
		t.Fatal(err)
	}
	if credit != "210.0000" || billStatus != "partially_paid" {
		t.Fatalf("bill credit=%s status=%s", credit, billStatus)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/supplier-debit-notes", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"applied"`) {
		t.Fatalf("debit notes: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/purchase-returns/"+created.Data.ID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"quantity":"20.000000"`) {
		t.Fatalf("return detail: %d %s", resp.StatusCode, body)
	}
	// Returning more than the receipt accepted is rejected.
	resp, body = env.do(t, http.MethodPost, "/api/v1/purchase-returns", token, map[string]any{
		"supplier_id": supplierID, "grn_id": grnID, "return_date": today,
		"lines": []map[string]any{{"material_id": materialID, "location_id": locationID,
			"quantity": "90", "unit_cost": "10", "tax_rate": "5"}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "OUT_OF_RANGE") {
		t.Fatalf("over-return: %d %s", resp.StatusCode, body)
	}
}
