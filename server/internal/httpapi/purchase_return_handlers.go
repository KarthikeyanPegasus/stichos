package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

type purchaseReturn struct {
	ID           string    `json:"id"`
	ReturnNumber string    `json:"return_number"`
	SupplierID   string    `json:"supplier_id"`
	SupplierName string    `json:"supplier_name"`
	GRNID        *string   `json:"grn_id,omitempty"`
	GRNNumber    *string   `json:"grn_number,omitempty"`
	ReturnDate   string    `json:"return_date"`
	Status       string    `json:"status"`
	Reason       string    `json:"reason"`
	Subtotal     string    `json:"subtotal"`
	TaxTotal     string    `json:"tax_total"`
	GrandTotal   string    `json:"grand_total"`
	DebitNoteID  *string   `json:"debit_note_id,omitempty"`
	DebitNoteNo  *string   `json:"debit_note_number,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

const purchaseReturnSelect = `
	SELECT r.id, r.return_number, r.supplier_id, s.name, r.grn_id, gr.grn_number,
	       r.return_date::text, r.status, r.reason, r.subtotal::text, r.tax_total::text,
	       r.grand_total::text, dn.id, dn.note_number, r.created_at
	FROM purchase_returns r
	JOIN suppliers s ON s.tenant_id=r.tenant_id AND s.id=r.supplier_id
	LEFT JOIN goods_receipts gr ON gr.tenant_id=r.tenant_id AND gr.id=r.grn_id
	LEFT JOIN supplier_debit_notes dn ON dn.tenant_id=r.tenant_id AND dn.return_id=r.id`

func scanPurchaseReturn(row rowScanner) (purchaseReturn, error) {
	var ret purchaseReturn
	err := row.Scan(&ret.ID, &ret.ReturnNumber, &ret.SupplierID, &ret.SupplierName, &ret.GRNID,
		&ret.GRNNumber, &ret.ReturnDate, &ret.Status, &ret.Reason, &ret.Subtotal,
		&ret.TaxTotal, &ret.GrandTotal, &ret.DebitNoteID, &ret.DebitNoteNo, &ret.CreatedAt)
	return ret, err
}

func (a *API) handleListPurchaseReturns(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), purchaseReturnSelect+`
		WHERE r.tenant_id=$1 ORDER BY r.created_at DESC LIMIT 200`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []purchaseReturn{}
	for rows.Next() {
		ret, err := scanPurchaseReturn(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, ret)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleGetPurchaseReturn(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	ret, err := scanPurchaseReturn(a.pool.QueryRow(r.Context(), purchaseReturnSelect+`
		WHERE r.tenant_id=$1 AND r.id=$2`, p.ActiveTenant.ID, id))
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.material_id, m.name, l.location_id, w.name, l.quantity::text,
		       l.unit_cost::text, l.tax_rate::text, l.line_total::text
		FROM purchase_return_lines l
		JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		JOIN warehouses w ON w.tenant_id=l.tenant_id AND w.id=l.location_id
		WHERE l.tenant_id=$1 AND l.return_id=$2`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	lines := []map[string]any{}
	for rows.Next() {
		var lineID, materialID, name, locationID, locationName, qty, cost, tax, total string
		if err := rows.Scan(&lineID, &materialID, &name, &locationID, &locationName, &qty, &cost, &tax, &total); err != nil {
			a.fail(w, r, err)
			return
		}
		lines = append(lines, map[string]any{"id": lineID, "material_id": materialID, "material_name": name,
			"location_id": locationID, "location_name": locationName, "quantity": qty,
			"unit_cost": cost, "tax_rate": tax, "line_total": total})
	}
	writeData(w, http.StatusOK, map[string]any{"return": ret, "lines": lines}, nil)
}

func (a *API) handleCreatePurchaseReturn(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.create") {
		return
	}
	var req struct {
		SupplierID string `json:"supplier_id"`
		GRNID      string `json:"grn_id"`
		ReturnDate string `json:"return_date"`
		Reason     string `json:"reason"`
		Notes      string `json:"notes"`
		Lines      []struct {
			MaterialID string `json:"material_id"`
			GRNLineID  string `json:"grn_line_id"`
			LocationID string `json:"location_id"`
			LotID      string `json:"lot_id"`
			Quantity   string `json:"quantity"`
			UnitCost   string `json:"unit_cost"`
			TaxRate    string `json:"tax_rate"`
		} `json:"lines"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.SupplierID); err != nil {
		a.fail(w, r, invalid("supplier_id", "INVALID", "Select a valid supplier."))
		return
	}
	date, err := parseDate(req.ReturnDate, "return_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Lines) == 0 || len(req.Lines) > 50 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "A return needs between 1 and 50 lines."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var supplierName string
	if err := a.pool.QueryRow(r.Context(), `SELECT name FROM suppliers WHERE tenant_id=$1 AND id=$2 AND status='active'`,
		tenantID, req.SupplierID).Scan(&supplierName); err != nil {
		a.fail(w, r, invalid("supplier_id", "NOT_FOUND", "Supplier was not found."))
		return
	}
	if req.GRNID != "" {
		var grnSupplier string
		if err := a.pool.QueryRow(r.Context(), `SELECT supplier_id::text FROM goods_receipts WHERE tenant_id=$1 AND id=$2`,
			tenantID, req.GRNID).Scan(&grnSupplier); err != nil {
			a.fail(w, r, invalid("grn_id", "NOT_FOUND", "Goods receipt was not found."))
			return
		}
		if grnSupplier != req.SupplierID {
			a.fail(w, r, invalid("grn_id", "MISMATCH", "The goods receipt belongs to another supplier."))
			return
		}
	}
	type computedLine struct {
		materialID, grnLineID, locationID, lotID string
		qty, cost, taxRate, subtotal, tax, total decimal.Decimal
	}
	lines := []computedLine{}
	subtotal, taxTotal := decimal.Zero, decimal.Zero
	for _, in := range req.Lines {
		if _, err := uuid.Parse(in.MaterialID); err != nil {
			a.fail(w, r, invalid("material_id", "INVALID", "Select a valid material."))
			return
		}
		if _, err := uuid.Parse(in.LocationID); err != nil {
			a.fail(w, r, invalid("location_id", "INVALID", "Select a valid warehouse."))
			return
		}
		qty, err := parseDecimal(in.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		cost, err := parseDecimal(defaultZeroString(in.UnitCost), "unit_cost", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		taxRate, err := parseDecimal(defaultZeroString(in.TaxRate), "tax_rate", decimal.Zero, decimal.NewFromInt(100), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if req.GRNID != "" {
			var accepted, already decimal.Decimal
			if in.GRNLineID != "" {
				if err := a.pool.QueryRow(r.Context(), `
					SELECT accepted_quantity FROM goods_receipt_lines
					WHERE tenant_id=$1 AND goods_receipt_id=$2 AND id=$3 AND material_id=$4`,
					tenantID, req.GRNID, in.GRNLineID, in.MaterialID).Scan(&accepted); err != nil {
					a.fail(w, r, invalid("grn_line_id", "NOT_FOUND", "The receipt line was not found."))
					return
				}
				_ = a.pool.QueryRow(r.Context(), `
					SELECT COALESCE(sum(l.quantity),0) FROM purchase_return_lines l
					JOIN purchase_returns r ON r.tenant_id=l.tenant_id AND r.id=l.return_id
					WHERE l.tenant_id=$1 AND l.grn_line_id=$2 AND r.status='posted'`, tenantID, in.GRNLineID).Scan(&already)
			} else {
				if err := a.pool.QueryRow(r.Context(), `
					SELECT COALESCE(sum(accepted_quantity),0) FROM goods_receipt_lines
					WHERE tenant_id=$1 AND goods_receipt_id=$2 AND material_id=$3`,
					tenantID, req.GRNID, in.MaterialID).Scan(&accepted); err != nil {
					a.fail(w, r, err)
					return
				}
				_ = a.pool.QueryRow(r.Context(), `
					SELECT COALESCE(sum(l.quantity),0) FROM purchase_return_lines l
					JOIN purchase_returns r ON r.tenant_id=l.tenant_id AND r.id=l.return_id
					WHERE l.tenant_id=$1 AND r.grn_id=$2 AND l.material_id=$3 AND r.status='posted'`,
					tenantID, req.GRNID, in.MaterialID).Scan(&already)
			}
			if qty.GreaterThan(accepted.Sub(already)) {
				a.fail(w, r, invalid("quantity", "OUT_OF_RANGE", "Return quantity exceeds the accepted quantity remaining on the receipt."))
				return
			}
		}
		lineSubtotal := qty.Mul(cost)
		lineTax := lineSubtotal.Mul(taxRate).Div(decimal.NewFromInt(100))
		subtotal = subtotal.Add(lineSubtotal)
		taxTotal = taxTotal.Add(lineTax)
		lines = append(lines, computedLine{materialID: in.MaterialID, grnLineID: in.GRNLineID,
			locationID: in.LocationID, lotID: in.LotID, qty: qty, cost: cost, taxRate: taxRate,
			subtotal: lineSubtotal, tax: lineTax, total: lineSubtotal.Add(lineTax)})
	}
	total := subtotal.Add(taxTotal)
	var returnID, number string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		generated, err := numbering.Next(r.Context(), tx, tenantID, "purchase_return", "PR-", 5)
		if err != nil {
			return err
		}
		number = generated
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO purchase_returns (tenant_id, return_number, supplier_id, grn_id, return_date,
			  status, reason, subtotal, tax_total, grand_total, notes, created_by)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,'draft',$6,$7,$8,$9,$10,$11) RETURNING id`,
			tenantID, number, req.SupplierID, req.GRNID, date.Format("2006-01-02"),
			strings.TrimSpace(req.Reason), subtotal.StringFixed(4), taxTotal.StringFixed(4),
			total.StringFixed(4), nullIfEmpty(req.Notes), p.User.ID).Scan(&returnID); err != nil {
			return err
		}
		for _, line := range lines {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO purchase_return_lines (tenant_id, return_id, material_id, grn_line_id,
				  location_id, lot_id, quantity, unit_cost, tax_rate, line_subtotal, tax_amount, line_total)
				VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,NULLIF($6,'')::uuid,$7,$8,$9,$10,$11,$12)`,
				tenantID, returnID, line.materialID, line.grnLineID, line.locationID, line.lotID,
				line.qty.String(), line.cost.StringFixed(4), line.taxRate.String(),
				line.subtotal.StringFixed(4), line.tax.StringFixed(4), line.total.StringFixed(4)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": returnID, "return_number": number,
		"grand_total": total.StringFixed(2)}, nil)
}

func (a *API) handlePurchaseReturnAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.create") {
		return
	}
	id := r.PathValue("id")
	action := r.PathValue("action")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	if action == "cancel" {
		tag, err := a.pool.Exec(r.Context(), `
			UPDATE purchase_returns SET status='cancelled', updated_at=now()
			WHERE tenant_id=$1 AND id=$2 AND status='draft'`, tenantID, id)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if tag.RowsAffected() == 0 {
			a.fail(w, r, invalid("status", "INVALID_STATE", "Only draft returns can be cancelled."))
			return
		}
		writeData(w, http.StatusOK, map[string]string{"status": "cancelled"}, nil)
		return
	}
	if action != "post" {
		a.fail(w, r, errNotFound)
		return
	}
	var debitNoteID, debitNoteNumber string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status, supplierID, returnDate, reason string
		var grandTotal decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT status, supplier_id::text, return_date::text, reason, grand_total
			FROM purchase_returns WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).
			Scan(&status, &supplierID, &returnDate, &reason, &grandTotal); err != nil {
			return err
		}
		if status != "draft" {
			return invalid("status", "INVALID_STATE", "Only draft returns can be posted.")
		}
		zeroLot := "00000000-0000-0000-0000-000000000000"
		rows, err := tx.Query(r.Context(), `
			SELECT id, material_id::text, location_id::text, COALESCE(lot_id::text,''), quantity, unit_cost
			FROM purchase_return_lines WHERE tenant_id=$1 AND return_id=$2 FOR UPDATE`, tenantID, id)
		if err != nil {
			return err
		}
		type line struct {
			id, materialID, locationID, lotID, qty, cost string
		}
		lines := []line{}
		for rows.Next() {
			var l line
			if err := rows.Scan(&l.id, &l.materialID, &l.locationID, &l.lotID, &l.qty, &l.cost); err != nil {
				rows.Close()
				return err
			}
			lines = append(lines, l)
		}
		rows.Close()
		txnNumber, err := numbering.Next(r.Context(), tx, tenantID, "inventory_txn", "TXN-", 6)
		if err != nil {
			return err
		}
		var txnID string
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO inventory_transactions (tenant_id, transaction_number, transaction_type,
			  transaction_date, source_document_type, source_document_id, notes, posted_at, posted_by)
			VALUES ($1,$2,'return',$3,'purchase_return',$4,$5,now(),$6) RETURNING id`,
			tenantID, txnNumber, returnDate, id, "Purchase return", p.User.ID).Scan(&txnID); err != nil {
			return err
		}
		for _, l := range lines {
			if err := validateWarehouse(r.Context(), tx, tenantID, l.locationID); err != nil {
				return err
			}
			lotID := l.lotID
			if lotID == "" {
				lotID = zeroLot
			}
			onHand, reserved, err := lockBalance(r.Context(), tx, tenantID, l.materialID, l.locationID, lotID)
			if err != nil {
				return err
			}
			qty := decimal.RequireFromString(l.qty)
			if onHand.Sub(qty).LessThan(reserved) {
				return invalid("quantity", "INSUFFICIENT_STOCK", "Return quantity exceeds the stock on hand at this location.")
			}
			if err := setBalance(r.Context(), tx, tenantID, l.materialID, l.locationID, lotID, onHand.Sub(qty), reserved); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO inventory_transaction_lines (tenant_id, transaction_id, material_id, lot_id,
				  from_location_id, quantity, base_quantity, unit_cost, value, line_type, notes)
				VALUES ($1,$2,$3,$4,$5,$6,$6,$7,$8,'return','Purchase return')`,
				tenantID, txnID, l.materialID, lotID, l.locationID, qty.String(),
				l.cost, qty.Mul(decimal.RequireFromString(l.cost)).StringFixed(4)); err != nil {
				return err
			}
		}
		noteNumber, err := numbering.Next(r.Context(), tx, tenantID, "supplier_debit_note", "DN-", 5)
		if err != nil {
			return err
		}
		debitNoteNumber = noteNumber
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO supplier_debit_notes (tenant_id, supplier_id, return_id, note_number, note_date, amount, notes)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
			tenantID, supplierID, id, noteNumber, returnDate, grandTotal.StringFixed(4),
			"Purchase return "+reason).Scan(&debitNoteID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE purchase_returns SET status='posted', posted_by=$3, posted_at=now(), updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, p.User.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'purchase.return_posted','purchase_return',$2,$3)`, tenantID, id,
			map[string]any{"return_id": id, "supplier_id": supplierID, "amount": grandTotal.StringFixed(2),
				"debit_note_id": debitNoteID}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "procurement.purchase_return_posted", EntityType: "purchase_return", EntityID: &id,
			After:         map[string]any{"amount": grandTotal.StringFixed(2), "debit_note_id": debitNoteID},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"status": "posted", "debit_note_id": debitNoteID,
		"debit_note_number": debitNoteNumber}, nil)
}

func (a *API) handleListSupplierDebitNotes(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT dn.id, dn.note_number, dn.note_date::text, dn.supplier_id, s.name, dn.amount::text,
		       dn.status, dn.applied_bill_id, b.bill_number, dn.created_at
		FROM supplier_debit_notes dn
		JOIN suppliers s ON s.tenant_id=dn.tenant_id AND s.id=dn.supplier_id
		LEFT JOIN supplier_bills b ON b.tenant_id=dn.tenant_id AND b.id=dn.applied_bill_id
		WHERE dn.tenant_id=$1 ORDER BY dn.created_at DESC LIMIT 200`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, number, date, supplierID, supplierName, amount, status string
		var appliedBillID, billNumber *string
		var createdAt time.Time
		if err := rows.Scan(&id, &number, &date, &supplierID, &supplierName, &amount, &status,
			&appliedBillID, &billNumber, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "note_number": number, "note_date": date,
			"supplier_id": supplierID, "supplier_name": supplierName, "amount": amount,
			"status": status, "applied_bill_id": appliedBillID, "applied_bill_number": billNumber,
			"created_at": createdAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleApplySupplierDebitNote(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		BillID string `json:"bill_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.BillID); err != nil {
		a.fail(w, r, invalid("bill_id", "INVALID", "Select a valid supplier bill."))
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var supplierID, status string
		var amount decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT supplier_id::text, status, amount FROM supplier_debit_notes
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).Scan(&supplierID, &status, &amount); err != nil {
			return err
		}
		if status != "open" {
			return invalid("status", "INVALID_STATE", "Only open debit notes can be applied.")
		}
		var billSupplier, billStatus string
		var grand, credit, paid decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT supplier_id::text, status, grand_total, credit_total, amount_paid
			FROM supplier_bills WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, req.BillID).
			Scan(&billSupplier, &billStatus, &grand, &credit, &paid); err != nil {
			return err
		}
		if billSupplier != supplierID {
			return invalid("bill_id", "MISMATCH", "The bill belongs to another supplier.")
		}
		if billStatus != "approved" && billStatus != "partially_paid" {
			return invalid("bill_id", "INVALID_STATE", "Only approved or partially paid bills can receive a debit note.")
		}
		outstanding := grand.Sub(credit).Sub(paid)
		if amount.GreaterThan(outstanding) {
			return invalid("amount", "OVER_ALLOCATED", "Debit note exceeds the bill outstanding balance.")
		}
		newCredit := credit.Add(amount)
		newStatus := "partially_paid"
		if newCredit.Add(paid).GreaterThanOrEqual(grand) {
			newStatus = "paid"
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE supplier_bills SET credit_total=$3, status=$4, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, req.BillID, newCredit.StringFixed(4), newStatus); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE supplier_debit_notes SET status='applied', applied_bill_id=$3, applied_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, req.BillID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "procurement.debit_note_applied", EntityType: "supplier_debit_note", EntityID: &id,
			After:         map[string]any{"bill_id": req.BillID, "amount": amount.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "applied"}, nil)
}
