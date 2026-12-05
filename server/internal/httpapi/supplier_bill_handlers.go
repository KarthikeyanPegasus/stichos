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

type supplierBill struct {
	ID           string    `json:"id"`
	BillNumber   string    `json:"bill_number"`
	SupplierID   string    `json:"supplier_id"`
	SupplierName string    `json:"supplier_name"`
	PONumber     *string   `json:"po_number,omitempty"`
	BillDate     string    `json:"bill_date"`
	DueDate      string    `json:"due_date"`
	Status       string    `json:"status"`
	Currency     string    `json:"currency"`
	Subtotal     string    `json:"subtotal"`
	TaxTotal     string    `json:"tax_total"`
	GrandTotal   string    `json:"grand_total"`
	AmountPaid   string    `json:"amount_paid"`
	CreditTotal  string    `json:"credit_total"`
	Outstanding  string    `json:"outstanding"`
	TDSSection   *string   `json:"tds_section,omitempty"`
	TDSRate      string    `json:"tds_rate"`
	TDSAmount    string    `json:"tds_amount"`
	NetPayable   string    `json:"net_payable"`
	CreatedAt    time.Time `json:"created_at"`
}

const supplierBillSelect = `
	SELECT b.id, b.bill_number, b.supplier_id, s.name, po.po_number, b.bill_date::text, b.due_date::text,
	       b.status, b.currency, b.subtotal::text, b.tax_total::text, b.grand_total::text,
	       b.amount_paid::text, b.credit_total::text,
	       (b.grand_total - b.credit_total - b.amount_paid)::text,
	       b.tds_section, b.tds_rate::text, b.tds_amount::text,
	       (b.grand_total - b.tds_amount)::text, b.created_at
	FROM supplier_bills b
	JOIN suppliers s ON s.tenant_id=b.tenant_id AND s.id=b.supplier_id
	LEFT JOIN purchase_orders po ON po.tenant_id=b.tenant_id AND po.id=b.purchase_order_id`

func scanSupplierBill(row rowScanner) (supplierBill, error) {
	var b supplierBill
	err := row.Scan(&b.ID, &b.BillNumber, &b.SupplierID, &b.SupplierName, &b.PONumber, &b.BillDate,
		&b.DueDate, &b.Status, &b.Currency, &b.Subtotal, &b.TaxTotal, &b.GrandTotal,
		&b.AmountPaid, &b.CreditTotal, &b.Outstanding, &b.TDSSection, &b.TDSRate, &b.TDSAmount,
		&b.NetPayable, &b.CreatedAt)
	return b, err
}

func (a *API) handleListSupplierBills(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), supplierBillSelect+`
		WHERE b.tenant_id=$1 ORDER BY b.created_at DESC LIMIT 200`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []supplierBill{}
	for rows.Next() {
		b, err := scanSupplierBill(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, b)
	}
	writeData(w, http.StatusOK, out, nil)
}

type supplierBillLineInput struct {
	Description string `json:"description"`
	Quantity    string `json:"quantity"`
	UnitRate    string `json:"unit_rate"`
	TaxRate     string `json:"tax_rate"`
}

func (a *API) handleCreateSupplierBill(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.create") {
		return
	}
	var req struct {
		SupplierID      string                  `json:"supplier_id"`
		PurchaseOrderID string                  `json:"purchase_order_id"`
		GoodsReceiptID  string                  `json:"goods_receipt_id"`
		BillNumber      string                  `json:"bill_number"`
		BillDate        string                  `json:"bill_date"`
		DueDate         string                  `json:"due_date"`
		Notes           string                  `json:"notes"`
		Lines           []supplierBillLineInput `json:"lines"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.SupplierID); err != nil {
		a.fail(w, r, invalid("supplier_id", "INVALID", "Select a valid supplier."))
		return
	}
	req.BillNumber = strings.TrimSpace(req.BillNumber)
	if req.BillNumber == "" {
		a.fail(w, r, invalid("bill_number", "REQUIRED", "Supplier bill number is required."))
		return
	}
	billDate, err := parseDate(req.BillDate, "bill_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	dueDate, err := parseDate(req.DueDate, "due_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if dueDate.Before(billDate) {
		a.fail(w, r, invalid("due_date", "DATE_ORDER", "Due date must not precede the bill date."))
		return
	}
	tenantID := p.ActiveTenant.ID
	if req.PurchaseOrderID != "" {
		var poSupplier string
		if err := a.pool.QueryRow(r.Context(), `SELECT supplier_id FROM purchase_orders WHERE tenant_id=$1 AND id=$2`,
			tenantID, req.PurchaseOrderID).Scan(&poSupplier); err != nil {
			a.fail(w, r, invalid("purchase_order_id", "NOT_FOUND", "Purchase order was not found."))
			return
		}
		if poSupplier != req.SupplierID {
			a.fail(w, r, invalid("supplier_id", "MISMATCH", "Supplier does not match the purchase order."))
			return
		}
		if len(req.Lines) == 0 {
			rows, err := a.pool.Query(r.Context(), `
				SELECT description, quantity::text, unit_rate::text, tax_rate::text
				FROM purchase_order_lines WHERE tenant_id=$1 AND purchase_order_id=$2 ORDER BY sort_order`,
				tenantID, req.PurchaseOrderID)
			if err != nil {
				a.fail(w, r, err)
				return
			}
			for rows.Next() {
				var line supplierBillLineInput
				if err := rows.Scan(&line.Description, &line.Quantity, &line.UnitRate, &line.TaxRate); err != nil {
					rows.Close()
					a.fail(w, r, err)
					return
				}
				req.Lines = append(req.Lines, line)
			}
			rows.Close()
		}
	}
	if len(req.Lines) == 0 {
		a.fail(w, r, invalid("lines", "REQUIRED", "Add at least one bill line."))
		return
	}
	type computed struct {
		line           supplierBillLineInput
		qty, rate, tax decimal.Decimal
		total          decimal.Decimal
	}
	var lines []computed
	subtotal := decimal.Zero
	taxTotal := decimal.Zero
	for _, in := range req.Lines {
		qty, err := parseDecimal(in.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		rate, err := parseDecimal(in.UnitRate, "unit_rate", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		taxRate := decimal.Zero
		if strings.TrimSpace(in.TaxRate) != "" {
			taxRate, err = parseDecimal(in.TaxRate, "tax_rate", decimal.Zero, decimal.NewFromInt(100), true)
			if err != nil {
				a.fail(w, r, err)
				return
			}
		}
		taxable := qty.Mul(rate)
		tax := taxable.Mul(taxRate).Div(decimal.NewFromInt(100))
		subtotal = subtotal.Add(taxable)
		taxTotal = taxTotal.Add(tax)
		lines = append(lines, computed{line: in, qty: qty, rate: rate, tax: tax, total: taxable.Add(tax)})
	}
	grandTotal := subtotal.Add(taxTotal)

	tenantID = p.ActiveTenant.ID
	var billID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO supplier_bills
				(tenant_id, bill_number, supplier_id, purchase_order_id, goods_receipt_id, bill_date, due_date,
				 status, subtotal, tax_total, grand_total, notes, created_by)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,$6,$7,'draft',$8,$9,$10,$11,$12)
			RETURNING id`,
			tenantID, req.BillNumber, req.SupplierID, req.PurchaseOrderID, req.GoodsReceiptID,
			billDate, dueDate, subtotal.StringFixed(4), taxTotal.StringFixed(4),
			grandTotal.StringFixed(4), nullIfEmpty(req.Notes), p.User.ID).Scan(&billID); err != nil {
			return err
		}
		for _, l := range lines {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO supplier_bill_lines
					(tenant_id, supplier_bill_id, description, quantity, unit_rate, tax_rate, line_total)
				VALUES ($1,$2,$3,$4,$5,$6,$7)`,
				tenantID, billID, l.line.Description, l.qty.String(), l.rate.String(),
				l.line.TaxRate, l.total.StringFixed(4)); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "supplier_bill.created", EntityType: "supplier_bill", EntityID: &billID,
			After:         map[string]any{"grand_total": grandTotal.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_BILL", "This supplier bill number already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	a.respondSupplierBill(w, r, tenantID, billID, http.StatusCreated)
}

func (a *API) handleApproveSupplierBill(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.approve") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE supplier_bills SET status='approved', updated_at=now()
		WHERE tenant_id=$1 AND id=$2 AND status='draft'`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Only draft supplier bills can be approved."))
		return
	}
	a.respondSupplierBill(w, r, p.ActiveTenant.ID, id, http.StatusOK)
}

func (a *API) respondSupplierBill(w http.ResponseWriter, r *http.Request, tenantID, id string, status int) {
	b, err := scanSupplierBill(a.pool.QueryRow(r.Context(), supplierBillSelect+`
		WHERE b.tenant_id=$1 AND b.id=$2`, tenantID, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, status, b, nil)
}

type supplierPayment struct {
	ID            string    `json:"id"`
	PaymentNumber string    `json:"payment_number"`
	SupplierID    string    `json:"supplier_id"`
	SupplierName  string    `json:"supplier_name"`
	PaymentDate   string    `json:"payment_date"`
	Amount        string    `json:"amount"`
	Allocated     string    `json:"allocated"`
	Method        string    `json:"method"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
}

func (a *API) handleListSupplierPayments(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT p.id, p.payment_number, p.supplier_id, s.name, p.payment_date::text, p.amount::text,
		       COALESCE((SELECT sum(a.amount) FROM supplier_payment_allocations a
		           WHERE a.tenant_id=p.tenant_id AND a.payment_id=p.id),0)::text,
		       p.method, p.status, p.created_at
		FROM supplier_payments p
		JOIN suppliers s ON s.tenant_id=p.tenant_id AND s.id=p.supplier_id
		WHERE p.tenant_id=$1 ORDER BY p.created_at DESC LIMIT 200`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []supplierPayment{}
	for rows.Next() {
		var sp supplierPayment
		if err := rows.Scan(&sp.ID, &sp.PaymentNumber, &sp.SupplierID, &sp.SupplierName, &sp.PaymentDate,
			&sp.Amount, &sp.Allocated, &sp.Method, &sp.Status, &sp.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, sp)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateSupplierPayment(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.post") {
		return
	}
	var req struct {
		SupplierID  string `json:"supplier_id"`
		PaymentDate string `json:"payment_date"`
		Amount      string `json:"amount"`
		Method      string `json:"method"`
		Reference   string `json:"reference"`
		Notes       string `json:"notes"`
		Allocations []struct {
			BillID string `json:"bill_id"`
			Amount string `json:"amount"`
		} `json:"allocations"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.SupplierID); err != nil {
		a.fail(w, r, invalid("supplier_id", "INVALID", "Select a valid supplier."))
		return
	}
	date, err := parseDate(req.PaymentDate, "payment_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	amount, err := parseDecimal(req.Amount, "amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Method == "" {
		req.Method = "bank_transfer"
	}
	tenantID := p.ActiveTenant.ID
	var paymentID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "supplier_payment", "SPAY-", 5)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO supplier_payments
				(tenant_id, payment_number, supplier_id, payment_date, amount, method, reference, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
			tenantID, number, req.SupplierID, date, amount.StringFixed(4), req.Method,
			nullIfEmpty(req.Reference), nullIfEmpty(req.Notes), p.User.ID).Scan(&paymentID); err != nil {
			return err
		}
		allocated := decimal.Zero
		for _, alloc := range req.Allocations {
			allocAmount, err := parseDecimal(alloc.Amount, "amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000_000), false)
			if err != nil {
				return err
			}
			allocated = allocated.Add(allocAmount)
			if allocated.GreaterThan(amount) {
				return invalid("allocations", "OVER_ALLOCATED", "Allocations cannot exceed the payment amount.")
			}
			var grand, credit, paid decimal.Decimal
			var status string
			if err := tx.QueryRow(r.Context(), `
				SELECT grand_total, credit_total, amount_paid, status FROM supplier_bills
				WHERE tenant_id=$1 AND id=$2 AND supplier_id=$3 FOR UPDATE`,
				tenantID, alloc.BillID, req.SupplierID).Scan(&grand, &credit, &paid, &status); err != nil {
				if err == pgx.ErrNoRows {
					return invalid("allocations", "NOT_FOUND", "A supplier bill was not found.")
				}
				return err
			}
			if status != "approved" && status != "partially_paid" {
				return invalid("allocations", "INVALID_STATE", "Only approved or partially paid bills can receive payments.")
			}
			if allocAmount.GreaterThan(grand.Sub(credit).Sub(paid)) {
				return invalid("allocations", "OVER_ALLOCATED", "Allocation exceeds the bill outstanding balance.")
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO supplier_payment_allocations (tenant_id, payment_id, bill_id, amount)
				VALUES ($1,$2,$3,$4)`, tenantID, paymentID, alloc.BillID, allocAmount.StringFixed(4)); err != nil {
				return err
			}
			newPaid := paid.Add(allocAmount)
			newStatus := "partially_paid"
			if newPaid.Add(credit).GreaterThanOrEqual(grand) {
				newStatus = "paid"
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE supplier_bills SET amount_paid=$3, status=$4, updated_at=now()
				WHERE tenant_id=$1 AND id=$2`, tenantID, alloc.BillID, newPaid.StringFixed(4), newStatus); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "supplier_payment.posted", EntityType: "supplier_payment", EntityID: &paymentID,
			After:         map[string]any{"amount": amount.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": paymentID}, nil)
}
