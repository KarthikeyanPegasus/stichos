package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/money"
	"github.com/sewio/sewio/internal/numbering"
)

type invoiceLine struct {
	ID            string  `json:"id"`
	Description   string  `json:"description"`
	HSNCode       *string `json:"hsn_code,omitempty"`
	Quantity      string  `json:"quantity"`
	Unit          string  `json:"unit"`
	UnitRate      string  `json:"unit_rate"`
	TaxRate       string  `json:"tax_rate"`
	TaxableAmount string  `json:"taxable_amount"`
	TaxAmount     string  `json:"tax_amount"`
	LineTotal     string  `json:"line_total"`
}

type invoice struct {
	ID            string        `json:"id"`
	InvoiceNumber string        `json:"invoice_number"`
	CustomerID    string        `json:"customer_id"`
	CustomerName  string        `json:"customer_name"`
	CustomerGSTIN *string       `json:"customer_gstin,omitempty"`
	OrderID       *string       `json:"order_id,omitempty"`
	InvoiceDate   string        `json:"invoice_date"`
	DueDate       string        `json:"due_date"`
	Status        string        `json:"status"`
	DisplayStatus string        `json:"display_status"`
	Currency      string        `json:"currency"`
	Subtotal      string        `json:"subtotal"`
	TaxTotal      string        `json:"tax_total"`
	RoundOff      string        `json:"round_off"`
	GrandTotal    string        `json:"grand_total"`
	CreditTotal   string        `json:"credit_total"`
	DebitTotal    string        `json:"debit_total"`
	AmountPaid    string        `json:"amount_paid"`
	Outstanding   string        `json:"outstanding"`
	AmountInWords string        `json:"amount_in_words"`
	Notes         *string       `json:"notes,omitempty"`
	Terms         *string       `json:"terms,omitempty"`
	IssuedAt      *time.Time    `json:"issued_at,omitempty"`
	Version       int           `json:"version"`
	CreatedAt     time.Time     `json:"created_at"`
	Lines         []invoiceLine `json:"lines,omitempty"`
}

const invoiceSelect = `
	SELECT i.id, i.invoice_number, i.customer_id, i.customer_name, i.customer_gstin, i.order_id,
	       i.invoice_date::text, i.due_date::text, i.status,
	       CASE WHEN i.status IN ('issued','partially_paid') AND i.due_date < CURRENT_DATE
	                 AND (i.grand_total + i.debit_total - i.credit_total) > i.amount_paid
	            THEN 'overdue' ELSE i.status END AS display_status,
	       i.currency, i.subtotal::text, i.tax_total::text, i.round_off::text, i.grand_total::text,
	       i.credit_total::text, i.debit_total::text,
	       i.amount_paid::text, (i.grand_total + i.debit_total - i.credit_total - i.amount_paid)::text,
	       i.notes, i.terms, i.issued_at, i.version, i.created_at
	FROM sales_invoices i`

func scanInvoice(row rowScanner) (invoice, error) {
	var inv invoice
	err := row.Scan(&inv.ID, &inv.InvoiceNumber, &inv.CustomerID, &inv.CustomerName,
		&inv.CustomerGSTIN, &inv.OrderID, &inv.InvoiceDate, &inv.DueDate, &inv.Status,
		&inv.DisplayStatus, &inv.Currency, &inv.Subtotal, &inv.TaxTotal, &inv.RoundOff,
		&inv.GrandTotal, &inv.CreditTotal, &inv.DebitTotal, &inv.AmountPaid, &inv.Outstanding,
		&inv.Notes, &inv.Terms,
		&inv.IssuedAt, &inv.Version, &inv.CreatedAt)
	if err != nil {
		return inv, err
	}
	inv.AmountInWords = money.AmountInWords(decimal.RequireFromString(inv.GrandTotal))
	return inv, nil
}

func (a *API) loadInvoiceLines(ctx context.Context, tenantID, invoiceID string) ([]invoiceLine, error) {
	rows, err := a.pool.Query(ctx, `
		SELECT id, description, hsn_code, quantity::text, unit, unit_rate::text, tax_rate::text,
		       taxable_amount::text, tax_amount::text, line_total::text
		FROM sales_invoice_lines
		WHERE tenant_id = $1 AND invoice_id = $2
		ORDER BY sort_order, created_at`, tenantID, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lines []invoiceLine
	for rows.Next() {
		var l invoiceLine
		if err := rows.Scan(&l.ID, &l.Description, &l.HSNCode, &l.Quantity, &l.Unit,
			&l.UnitRate, &l.TaxRate, &l.TaxableAmount, &l.TaxAmount, &l.LineTotal); err != nil {
			return nil, err
		}
		lines = append(lines, l)
	}
	return lines, rows.Err()
}

func (a *API) loadInvoice(ctx context.Context, tenantID, id string) (invoice, error) {
	inv, err := scanInvoice(a.pool.QueryRow(ctx, invoiceSelect+`
		WHERE i.tenant_id = $1 AND i.id = $2`, tenantID, id))
	if err != nil {
		return invoice{}, err
	}
	inv.Lines, err = a.loadInvoiceLines(ctx, tenantID, id)
	return inv, err
}

type invoiceLineInput struct {
	Description string `json:"description"`
	HSNCode     string `json:"hsn_code"`
	Quantity    string `json:"quantity"`
	Unit        string `json:"unit"`
	UnitRate    string `json:"unit_rate"`
	TaxRate     string `json:"tax_rate"`
}

type invoiceCreateRequest struct {
	CustomerID  string             `json:"customer_id"`
	OrderID     string             `json:"order_id"`
	InvoiceDate string             `json:"invoice_date"`
	DueDate     string             `json:"due_date"`
	Notes       string             `json:"notes"`
	Terms       string             `json:"terms"`
	Lines       []invoiceLineInput `json:"lines"`
}

func (a *API) handleCreateInvoice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.create") {
		return
	}
	var req invoiceCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.CustomerID); err != nil {
		a.fail(w, r, invalid("customer_id", "INVALID", "Select a valid customer."))
		return
	}
	invoiceDate, err := parseDate(req.InvoiceDate, "invoice_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	dueDate, err := parseDate(req.DueDate, "due_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if dueDate.Before(invoiceDate) {
		a.fail(w, r, invalid("due_date", "DATE_ORDER", "Due date must not precede the invoice date."))
		return
	}
	tenantID := p.ActiveTenant.ID
	if strings.TrimSpace(req.Terms) == "" {
		req.Terms = a.tenantPreferenceString(r, tenantID, "billing.invoice_terms")
	}

	var customerName string
	var customerGSTIN *string
	var gstApplicable bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT name, gstin, gst_applicable FROM customers WHERE tenant_id = $1 AND id = $2 AND status = 'active'`,
		tenantID, req.CustomerID).Scan(&customerName, &customerGSTIN, &gstApplicable); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, invalid("customer_id", "NOT_FOUND", "Customer was not found."))
			return
		}
		a.fail(w, r, err)
		return
	}

	// An invoice can be generated from an order; order lines are copied and
	// snapshotted at invoice creation.
	if req.OrderID != "" {
		if _, err := uuid.Parse(req.OrderID); err != nil {
			a.fail(w, r, invalid("order_id", "INVALID", "Order id is invalid."))
			return
		}
		var orderCustomer string
		if err := a.pool.QueryRow(r.Context(), `
			SELECT customer_id FROM sales_orders WHERE tenant_id = $1 AND id = $2`,
			tenantID, req.OrderID).Scan(&orderCustomer); err != nil {
			if err == pgx.ErrNoRows {
				a.fail(w, r, invalid("order_id", "NOT_FOUND", "Order was not found."))
				return
			}
			a.fail(w, r, err)
			return
		}
		if orderCustomer != req.CustomerID {
			a.fail(w, r, invalid("customer_id", "MISMATCH", "The customer does not match the selected order."))
			return
		}
		var alreadyInvoiced bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM sales_invoices
				WHERE tenant_id = $1 AND order_id = $2 AND status <> 'void')`,
			tenantID, req.OrderID).Scan(&alreadyInvoiced); err != nil {
			a.fail(w, r, err)
			return
		}
		if alreadyInvoiced {
			writeError(w, r, http.StatusConflict, "INVOICE_EXISTS", "An active invoice already exists for this order.")
			return
		}
		if len(req.Lines) == 0 {
			rows, err := a.pool.Query(r.Context(), `
				SELECT description, quantity::text, unit, unit_rate::text, tax_rate::text
				FROM sales_order_lines WHERE tenant_id = $1 AND order_id = $2 ORDER BY sort_order`,
				tenantID, req.OrderID)
			if err != nil {
				a.fail(w, r, err)
				return
			}
			defer rows.Close()
			for rows.Next() {
				var in invoiceLineInput
				if err := rows.Scan(&in.Description, &in.Quantity, &in.Unit, &in.UnitRate, &in.TaxRate); err != nil {
					a.fail(w, r, err)
					return
				}
				req.Lines = append(req.Lines, in)
			}
			if err := rows.Err(); err != nil {
				a.fail(w, r, err)
				return
			}
		}
	}
	if len(req.Lines) == 0 || len(req.Lines) > 50 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "An invoice needs between 1 and 50 lines."))
		return
	}

	type computedLine struct {
		input   invoiceLineInput
		qty     decimal.Decimal
		rate    decimal.Decimal
		taxRate decimal.Decimal
		taxable decimal.Decimal
		tax     decimal.Decimal
		total   decimal.Decimal
	}
	var lines []computedLine
	subtotal := decimal.Zero
	taxTotal := decimal.Zero
	for _, in := range req.Lines {
		in.Description = strings.TrimSpace(in.Description)
		in.HSNCode = strings.TrimSpace(in.HSNCode)
		if in.Description == "" || len(in.Description) > 500 || len(in.HSNCode) > 20 {
			a.fail(w, r, invalid("lines", "INVALID", "Line descriptions must be 500 characters and HSN codes 20 characters or fewer."))
			return
		}
		if in.Unit == "" {
			in.Unit = "pcs"
		}
		if len(in.Unit) > 20 {
			a.fail(w, r, invalid("lines", "TOO_LONG", "Unit must be 20 characters or fewer."))
			return
		}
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
		taxRate, err := parseDecimal(in.TaxRate, "tax_rate", decimal.Zero, decimal.NewFromInt(100), true)
		if err != nil && strings.TrimSpace(in.TaxRate) != "" {
			a.fail(w, r, err)
			return
		}
		if strings.TrimSpace(in.TaxRate) == "" {
			taxRate = decimal.Zero
			in.TaxRate = "0"
		}
		// Customers marked as not GST-applicable are billed without tax,
		// even when the line (or a copied order line) carries a tax rate.
		if !gstApplicable {
			taxRate = decimal.Zero
			in.TaxRate = "0"
		}
		taxable := qty.Mul(rate)
		tax := taxable.Mul(taxRate).Div(decimal.NewFromInt(100))
		total := taxable.Add(tax)
		subtotal = subtotal.Add(taxable)
		taxTotal = taxTotal.Add(tax)
		lines = append(lines, computedLine{input: in, qty: qty, rate: rate, taxRate: taxRate, taxable: taxable, tax: tax, total: total})
	}
	rawTotal := subtotal.Add(taxTotal)
	grandTotal := rawTotal.Round(0)
	roundOff := grandTotal.Sub(rawTotal)

	var invoiceID, invoiceNumber string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "invoice", "INV-", 5)
		if err != nil {
			return err
		}
		invoiceNumber = number
		var orderID any
		if req.OrderID != "" {
			orderID = req.OrderID
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO sales_invoices
				(tenant_id, invoice_number, customer_id, order_id, invoice_date, due_date, status,
				 currency, customer_name, customer_gstin, subtotal, tax_total, round_off, grand_total,
				 notes, terms, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,'draft',$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
			RETURNING id`,
			tenantID, number, req.CustomerID, orderID, invoiceDate, dueDate, p.ActiveTenant.Currency,
			customerName, customerGSTIN, subtotal.StringFixed(4), taxTotal.StringFixed(4),
			roundOff.StringFixed(4), grandTotal.StringFixed(4), nullIfEmpty(req.Notes), nullIfEmpty(req.Terms), p.User.ID,
		).Scan(&invoiceID); err != nil {
			return err
		}
		for i, l := range lines {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO sales_invoice_lines
					(tenant_id, invoice_id, description, hsn_code, quantity, unit, unit_rate, tax_rate,
					 taxable_amount, tax_amount, line_total, sort_order)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
				tenantID, invoiceID, l.input.Description, nullIfEmpty(l.input.HSNCode), l.qty.String(),
				l.input.Unit, l.rate.String(), l.taxRate.String(), l.taxable.StringFixed(4),
				l.tax.StringFixed(4), l.total.StringFixed(4), i,
			); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, 'invoice.created', 'sales_invoice', $2, $3)`,
			tenantID, invoiceID, map[string]any{
				"invoice_id": invoiceID, "invoice_number": invoiceNumber,
				"customer_id": req.CustomerID, "grand_total": grandTotal.StringFixed(2),
			}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "invoice.created", EntityType: "sales_invoice", EntityID: &invoiceID,
			After:         map[string]any{"invoice_number": invoiceNumber, "grand_total": grandTotal.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	inv, err := a.loadInvoice(r.Context(), tenantID, invoiceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, inv, nil)
}

func (a *API) handleListInvoices(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	customerID := strings.TrimSpace(r.URL.Query().Get("customer_id"))
	overdue := r.URL.Query().Get("overdue") == "true"
	limit, err := parseLimit(r.URL.Query().Get("limit"), 50)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var cursorTime *time.Time
	var cursorID *string
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		t, id, err := decodePageCursor(raw)
		if err != nil {
			a.fail(w, r, invalid("cursor", "INVALID", "Cursor is invalid."))
			return
		}
		cursorTime, cursorID = &t, &id
	}
	rows, err := a.pool.Query(r.Context(), invoiceSelect+`
		WHERE i.tenant_id = $1
		  AND ($2 = '' OR i.status = $2)
		  AND (NULLIF($3,'')::uuid IS NULL OR i.customer_id = NULLIF($3,'')::uuid)
		  AND (NOT $4 OR (i.status IN ('issued','partially_paid') AND i.due_date < CURRENT_DATE
		       AND (i.grand_total + i.debit_total - i.credit_total) > i.amount_paid))
		  AND ($5::timestamptz IS NULL OR (i.created_at, i.id) < ($5::timestamptz, $6::uuid))
		ORDER BY i.created_at DESC, i.id DESC
		LIMIT $7`, p.ActiveTenant.ID, status, customerID, overdue, cursorTime, cursorID, limit+1)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []invoice{}
	for rows.Next() {
		inv, err := scanInvoice(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, inv)
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	meta := map[string]any{"limit": limit, "next_cursor": nil}
	if len(out) > limit {
		last := out[limit-1]
		out = out[:limit]
		meta["next_cursor"] = encodePageCursor(last.CreatedAt, last.ID)
	}
	writeData(w, http.StatusOK, out, meta)
}

func (a *API) handleGetInvoice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	inv, err := a.loadInvoice(r.Context(), p.ActiveTenant.ID, id)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, inv, nil)
}

func (a *API) handleIssueInvoice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.post") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status string
		var grandTotal decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT status, grand_total FROM sales_invoices
			WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, tenantID, id).Scan(&status, &grandTotal); err != nil {
			return err
		}
		if status != "draft" {
			return invalid("status", "INVALID_TRANSITION", "Only draft invoices can be issued.")
		}
		if grandTotal.LessThanOrEqual(decimal.Zero) {
			return invalid("total", "INVALID", "An invoice must have a positive total before it can be issued.")
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE sales_invoices SET status = 'issued', issued_at = now(), version = version + 1
			WHERE tenant_id = $1 AND id = $2`, tenantID, id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, 'invoice.issued', 'sales_invoice', $2, $3)`,
			tenantID, id, map[string]any{"invoice_id": id}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "invoice.issued", EntityType: "sales_invoice", EntityID: &id,
			After: map[string]any{"status": "issued"}, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	inv, err := a.loadInvoice(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, inv, nil)
}

func (a *API) handleVoidInvoice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.void") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req orderActionRequest
	if err := decodeOptionalJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status string
		var paid decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT status, amount_paid FROM sales_invoices
			WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, tenantID, id).Scan(&status, &paid); err != nil {
			return err
		}
		if status == "void" || status == "paid" || paid.GreaterThan(decimal.Zero) {
			return invalid("status", "INVALID_TRANSITION", "A paid or partially paid invoice cannot be voided.")
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE sales_invoices SET status = 'void', version = version + 1 WHERE tenant_id = $1 AND id = $2`,
			tenantID, id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "invoice.voided", EntityType: "sales_invoice", EntityID: &id,
			Before: map[string]any{"status": status}, After: map[string]any{"status": "void"},
			Reason: req.Reason, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	inv, err := a.loadInvoice(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, inv, nil)
}

// ---------------------------------------------------------------------------
// Receipts and allocations
// ---------------------------------------------------------------------------

type receiptAllocation struct {
	ID            string `json:"id"`
	InvoiceID     string `json:"invoice_id"`
	InvoiceNumber string `json:"invoice_number"`
	Amount        string `json:"amount"`
}

type receipt struct {
	ID            string              `json:"id"`
	ReceiptNumber string              `json:"receipt_number"`
	CustomerID    string              `json:"customer_id"`
	CustomerName  string              `json:"customer_name"`
	ReceiptDate   string              `json:"receipt_date"`
	Amount        string              `json:"amount"`
	Allocated     string              `json:"allocated"`
	Unallocated   string              `json:"unallocated"`
	Method        string              `json:"method"`
	Reference     *string             `json:"reference,omitempty"`
	Notes         *string             `json:"notes,omitempty"`
	Status        string              `json:"status"`
	CreatedAt     time.Time           `json:"created_at"`
	Allocations   []receiptAllocation `json:"allocations,omitempty"`
}

const receiptSelect = `
	SELECT r.id, r.receipt_number, r.customer_id, c.name, r.receipt_date::text,
	       r.amount::text, COALESCE((SELECT sum(a.amount) FROM receipt_allocations a
	           WHERE a.tenant_id = r.tenant_id AND a.receipt_id = r.id),0)::text,
	       r.method, r.reference, r.notes, r.status, r.created_at
	FROM customer_receipts r
	JOIN customers c ON c.tenant_id = r.tenant_id AND c.id = r.customer_id`

func scanReceipt(row rowScanner) (receipt, error) {
	var rc receipt
	err := row.Scan(&rc.ID, &rc.ReceiptNumber, &rc.CustomerID, &rc.CustomerName, &rc.ReceiptDate,
		&rc.Amount, &rc.Allocated, &rc.Method, &rc.Reference, &rc.Notes, &rc.Status, &rc.CreatedAt)
	if err != nil {
		return rc, err
	}
	amount := decimal.RequireFromString(rc.Amount)
	allocated := decimal.RequireFromString(rc.Allocated)
	rc.Unallocated = moneyString(amount.Sub(allocated))
	return rc, nil
}

func (a *API) loadReceipt(ctx context.Context, tenantID, id string) (receipt, error) {
	rc, err := scanReceipt(a.pool.QueryRow(ctx, receiptSelect+`
		WHERE r.tenant_id = $1 AND r.id = $2`, tenantID, id))
	if err != nil {
		return receipt{}, err
	}
	rows, err := a.pool.Query(ctx, `
		SELECT a.id, a.invoice_id, i.invoice_number, a.amount::text
		FROM receipt_allocations a
		JOIN sales_invoices i ON i.tenant_id = a.tenant_id AND i.id = a.invoice_id
		WHERE a.tenant_id = $1 AND a.receipt_id = $2
		ORDER BY a.created_at`, tenantID, id)
	if err != nil {
		return receipt{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var al receiptAllocation
		if err := rows.Scan(&al.ID, &al.InvoiceID, &al.InvoiceNumber, &al.Amount); err != nil {
			return receipt{}, err
		}
		rc.Allocations = append(rc.Allocations, al)
	}
	return rc, rows.Err()
}

type allocationInput struct {
	InvoiceID string `json:"invoice_id"`
	Amount    string `json:"amount"`
}

type receiptCreateRequest struct {
	CustomerID  string            `json:"customer_id"`
	ReceiptDate string            `json:"receipt_date"`
	Amount      string            `json:"amount"`
	Method      string            `json:"method"`
	Reference   string            `json:"reference"`
	Notes       string            `json:"notes"`
	Allocations []allocationInput `json:"allocations"`
}

func (a *API) handleCreateReceipt(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.post") {
		return
	}
	var req receiptCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.CustomerID); err != nil {
		a.fail(w, r, invalid("customer_id", "INVALID", "Select a valid customer."))
		return
	}
	date, err := parseDate(req.ReceiptDate, "receipt_date")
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
		req.Method = "cash"
	}
	switch req.Method {
	case "cash", "upi", "bank_transfer", "cheque", "card", "other":
	default:
		a.fail(w, r, invalid("method", "INVALID", "Payment method is not supported."))
		return
	}
	if len(req.Reference) > 160 || len(req.CustomerID) == 0 {
		a.fail(w, r, invalid("reference", "TOO_LONG", "Reference must be 160 characters or fewer."))
		return
	}

	var customerName string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT name FROM customers WHERE tenant_id = $1 AND id = $2 AND status = 'active'`,
		p.ActiveTenant.ID, req.CustomerID).Scan(&customerName); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, invalid("customer_id", "NOT_FOUND", "Customer was not found."))
			return
		}
		a.fail(w, r, err)
		return
	}

	type alloc struct {
		invoiceID string
		amount    decimal.Decimal
	}
	var allocations []alloc
	totalAllocated := decimal.Zero
	seen := map[string]bool{}
	for _, in := range req.Allocations {
		if _, err := uuid.Parse(in.InvoiceID); err != nil {
			a.fail(w, r, invalid("allocations", "INVALID", "Each allocation needs a valid invoice id."))
			return
		}
		if seen[in.InvoiceID] {
			a.fail(w, r, invalid("allocations", "DUPLICATE", "An invoice can only be allocated once per receipt."))
			return
		}
		seen[in.InvoiceID] = true
		allocAmount, err := parseDecimal(in.Amount, "amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		totalAllocated = totalAllocated.Add(allocAmount)
		allocations = append(allocations, alloc{invoiceID: in.InvoiceID, amount: allocAmount})
	}
	if totalAllocated.GreaterThan(amount) {
		a.fail(w, r, invalid("allocations", "OVER_ALLOCATED", "Allocations cannot exceed the receipt amount."))
		return
	}

	tenantID := p.ActiveTenant.ID
	var receiptID, receiptNumber string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "receipt", "RCP-", 5)
		if err != nil {
			return err
		}
		receiptNumber = number
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO customer_receipts
				(tenant_id, receipt_number, customer_id, receipt_date, amount, method, reference, notes, status, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'posted',$9)
			RETURNING id`,
			tenantID, number, req.CustomerID, date, amount.StringFixed(4), req.Method,
			nullIfEmpty(req.Reference), nullIfEmpty(req.Notes), p.User.ID,
		).Scan(&receiptID); err != nil {
			return err
		}

		for _, al := range allocations {
			var status string
			var grandTotal, creditTotal, debitTotal, amountPaid decimal.Decimal
			if err := tx.QueryRow(r.Context(), `
				SELECT status, grand_total, credit_total, debit_total, amount_paid FROM sales_invoices
				WHERE tenant_id = $1 AND id = $2 AND customer_id = $3 FOR UPDATE`,
				tenantID, al.invoiceID, req.CustomerID).Scan(&status, &grandTotal, &creditTotal, &debitTotal, &amountPaid); err != nil {
				if err == pgx.ErrNoRows {
					return invalid("allocations", "NOT_FOUND", "An invoice was not found for this customer.")
				}
				return err
			}
			if status != "issued" && status != "partially_paid" {
				return invalid("allocations", "INVALID_STATE", "Only issued or partially paid invoices can receive payments.")
			}
			outstanding := grandTotal.Add(debitTotal).Sub(creditTotal).Sub(amountPaid)
			if al.amount.GreaterThan(outstanding) {
				return invalid("allocations", "OVER_ALLOCATED", "Allocation exceeds the invoice outstanding balance.")
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO receipt_allocations (tenant_id, receipt_id, invoice_id, amount)
				VALUES ($1,$2,$3,$4)`, tenantID, receiptID, al.invoiceID, al.amount.StringFixed(4)); err != nil {
				return err
			}
			newPaid := amountPaid.Add(al.amount)
			newStatus := "partially_paid"
			if newPaid.GreaterThanOrEqual(grandTotal.Add(debitTotal).Sub(creditTotal)) {
				newStatus = "paid"
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE sales_invoices SET amount_paid = $3, status = $4, version = version + 1
				WHERE tenant_id = $1 AND id = $2`, tenantID, al.invoiceID, newPaid.StringFixed(4), newStatus); err != nil {
				return err
			}
		}

		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, 'payment.received', 'customer_receipt', $2, $3)`,
			tenantID, receiptID, map[string]any{
				"receipt_id": receiptID, "receipt_number": receiptNumber,
				"customer_id": req.CustomerID, "amount": amount.StringFixed(2),
			}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "payment.received", EntityType: "customer_receipt", EntityID: &receiptID,
			After:         map[string]any{"receipt_number": receiptNumber, "amount": amount.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rc, err := a.loadReceipt(r.Context(), tenantID, receiptID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, rc, nil)
}

func (a *API) handleListReceipts(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	customerID := strings.TrimSpace(r.URL.Query().Get("customer_id"))
	rows, err := a.pool.Query(r.Context(), receiptSelect+`
		WHERE r.tenant_id = $1
		  AND (NULLIF($2,'')::uuid IS NULL OR r.customer_id = NULLIF($2,'')::uuid)
		ORDER BY r.receipt_date DESC, r.created_at DESC
		LIMIT 100`, p.ActiveTenant.ID, customerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []receipt{}
	for rows.Next() {
		rc, err := scanReceipt(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, rc)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleGetReceipt(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rc, err := a.loadReceipt(r.Context(), p.ActiveTenant.ID, id)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rc, nil)
}
