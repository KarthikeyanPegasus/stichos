package httpapi

import (
	"context"
	"fmt"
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

type creditNoteLine struct {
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
	SortOrder     int     `json:"sort_order"`
}

type creditNote struct {
	ID            string           `json:"id"`
	NoteNumber    string           `json:"note_number"`
	NoteType      string           `json:"note_type"`
	CustomerID    string           `json:"customer_id"`
	CustomerName  string           `json:"customer_name"`
	CustomerGSTIN *string          `json:"customer_gstin,omitempty"`
	InvoiceID     *string          `json:"invoice_id,omitempty"`
	InvoiceNumber *string          `json:"invoice_number,omitempty"`
	NoteDate      string           `json:"note_date"`
	Status        string           `json:"status"`
	Reason        *string          `json:"reason,omitempty"`
	Currency      string           `json:"currency"`
	Subtotal      string           `json:"subtotal"`
	TaxTotal      string           `json:"tax_total"`
	RoundOff      string           `json:"round_off"`
	GrandTotal    string           `json:"grand_total"`
	AmountInWords string           `json:"amount_in_words"`
	IssuedAt      *time.Time       `json:"issued_at,omitempty"`
	VoidedAt      *time.Time       `json:"voided_at,omitempty"`
	Version       int              `json:"version"`
	CreatedAt     time.Time        `json:"created_at"`
	Lines         []creditNoteLine `json:"lines,omitempty"`
}

type creditNoteLineInput struct {
	Description string `json:"description"`
	HSNCode     string `json:"hsn_code"`
	Quantity    string `json:"quantity"`
	Unit        string `json:"unit"`
	UnitRate    string `json:"unit_rate"`
	TaxRate     string `json:"tax_rate"`
}

func (a *API) handleListCreditNotes(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	noteType := strings.TrimSpace(r.URL.Query().Get("type"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT n.id, n.note_number, n.note_type, n.customer_id, n.customer_name, n.customer_gstin,
		       n.invoice_id, i.invoice_number, n.note_date::text, n.status, n.reason, n.currency,
		       n.subtotal::text, n.tax_total::text, n.round_off::text, n.grand_total::text,
		       n.issued_at, n.voided_at, n.version, n.created_at
		FROM credit_notes n
		LEFT JOIN sales_invoices i ON i.tenant_id=n.tenant_id AND i.id=n.invoice_id
		WHERE n.tenant_id=$1 AND ($2='' OR n.note_type=$2)
		ORDER BY n.created_at DESC`, p.ActiveTenant.ID, noteType)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []creditNote{}
	for rows.Next() {
		note, err := scanCreditNote(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, note)
	}
	writeData(w, http.StatusOK, out, nil)
}

func scanCreditNote(row rowScanner) (creditNote, error) {
	var n creditNote
	if err := row.Scan(&n.ID, &n.NoteNumber, &n.NoteType, &n.CustomerID, &n.CustomerName,
		&n.CustomerGSTIN, &n.InvoiceID, &n.InvoiceNumber, &n.NoteDate, &n.Status, &n.Reason,
		&n.Currency, &n.Subtotal, &n.TaxTotal, &n.RoundOff, &n.GrandTotal, &n.IssuedAt,
		&n.VoidedAt, &n.Version, &n.CreatedAt); err != nil {
		return n, err
	}
	n.AmountInWords = money.AmountInWords(decimal.RequireFromString(n.GrandTotal))
	return n, nil
}

func (a *API) loadCreditNote(ctx context.Context, tenantID, id string) (creditNote, error) {
	row := a.pool.QueryRow(ctx, `
		SELECT n.id, n.note_number, n.note_type, n.customer_id, n.customer_name, n.customer_gstin,
		       n.invoice_id, i.invoice_number, n.note_date::text, n.status, n.reason, n.currency,
		       n.subtotal::text, n.tax_total::text, n.round_off::text, n.grand_total::text,
		       n.issued_at, n.voided_at, n.version, n.created_at
		FROM credit_notes n
		LEFT JOIN sales_invoices i ON i.tenant_id=n.tenant_id AND i.id=n.invoice_id
		WHERE n.tenant_id=$1 AND n.id=$2`, tenantID, id)
	note, err := scanCreditNote(row)
	if err != nil {
		return note, err
	}
	rows, err := a.pool.Query(ctx, `
		SELECT id, description, hsn_code, quantity::text, unit, unit_rate::text, tax_rate::text,
		       taxable_amount::text, tax_amount::text, line_total::text, sort_order
		FROM credit_note_lines WHERE tenant_id=$1 AND credit_note_id=$2 ORDER BY sort_order`,
		tenantID, id)
	if err != nil {
		return note, err
	}
	defer rows.Close()
	note.Lines = []creditNoteLine{}
	for rows.Next() {
		var line creditNoteLine
		if err := rows.Scan(&line.ID, &line.Description, &line.HSNCode, &line.Quantity, &line.Unit,
			&line.UnitRate, &line.TaxRate, &line.TaxableAmount, &line.TaxAmount, &line.LineTotal,
			&line.SortOrder); err != nil {
			return note, err
		}
		note.Lines = append(note.Lines, line)
	}
	return note, rows.Err()
}

func (a *API) handleCreateCreditNote(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.edit") {
		return
	}
	var req struct {
		NoteType   string                `json:"note_type"`
		CustomerID string                `json:"customer_id"`
		InvoiceID  string                `json:"invoice_id"`
		NoteDate   string                `json:"note_date"`
		Reason     string                `json:"reason"`
		Lines      []creditNoteLineInput `json:"lines"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.NoteType != "credit" && req.NoteType != "debit" {
		a.fail(w, r, invalid("note_type", "INVALID", "Note type must be credit or debit."))
		return
	}
	if _, err := uuid.Parse(req.CustomerID); err != nil {
		a.fail(w, r, invalid("customer_id", "INVALID", "Select a valid customer."))
		return
	}
	noteDate, err := parseDate(req.NoteDate, "note_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Lines) == 0 || len(req.Lines) > 100 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "A note needs between 1 and 100 lines."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var customerName string
	var customerGSTIN *string
	var gstApplicable bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT name, gstin, gst_applicable FROM customers WHERE tenant_id=$1 AND id=$2`,
		tenantID, req.CustomerID).Scan(&customerName, &customerGSTIN, &gstApplicable); err != nil {
		a.fail(w, r, invalid("customer_id", "NOT_FOUND", "Customer was not found."))
		return
	}
	var invoiceID *string
	if req.InvoiceID != "" {
		if _, err := uuid.Parse(req.InvoiceID); err != nil {
			a.fail(w, r, invalid("invoice_id", "INVALID", "Select a valid invoice."))
			return
		}
		var invoiceCustomer, status string
		if err := a.pool.QueryRow(r.Context(), `
			SELECT customer_id, status FROM sales_invoices WHERE tenant_id=$1 AND id=$2`,
			tenantID, req.InvoiceID).Scan(&invoiceCustomer, &status); err != nil {
			a.fail(w, r, invalid("invoice_id", "NOT_FOUND", "Invoice was not found."))
			return
		}
		if invoiceCustomer != req.CustomerID {
			a.fail(w, r, invalid("invoice_id", "CUSTOMER_MISMATCH", "Invoice belongs to a different customer."))
			return
		}
		if status == "draft" || status == "void" {
			a.fail(w, r, invalid("invoice_id", "INVALID_STATE", "Only issued invoices can be linked."))
			return
		}
		invoiceID = &req.InvoiceID
	}
	type computed struct {
		in      creditNoteLineInput
		qty     decimal.Decimal
		rate    decimal.Decimal
		taxRate decimal.Decimal
		taxable decimal.Decimal
		tax     decimal.Decimal
		total   decimal.Decimal
	}
	var lines []computed
	subtotal, taxTotal := decimal.Zero, decimal.Zero
	for _, in := range req.Lines {
		description := strings.TrimSpace(in.Description)
		if description == "" {
			a.fail(w, r, invalid("description", "REQUIRED", "A note line needs a description."))
			return
		}
		qty, err := parseDecimal(in.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		rate, err := parseDecimal(in.UnitRate, "unit_rate", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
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
		if !gstApplicable {
			taxRate = decimal.Zero
			in.TaxRate = "0"
		}
		taxable := qty.Mul(rate)
		tax := taxable.Mul(taxRate).Div(decimal.NewFromInt(100))
		unit := strings.TrimSpace(in.Unit)
		if unit == "" {
			unit = "pcs"
		}
		lines = append(lines, computed{in: in, qty: qty, rate: rate, taxRate: taxRate,
			taxable: taxable, tax: tax, total: taxable.Add(tax)})
		subtotal = subtotal.Add(taxable)
		taxTotal = taxTotal.Add(tax)
	}
	rawTotal := subtotal.Add(taxTotal)
	total := rawTotal.Round(0)
	roundOff := total.Sub(rawTotal)
	var id, noteNumber string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		prefix := "CN-"
		sequence := "credit_note"
		if req.NoteType == "debit" {
			prefix = "DN-"
			sequence = "debit_note"
		}
		number, err := numbering.Next(r.Context(), tx, tenantID, sequence, prefix, 5)
		if err != nil {
			return err
		}
		noteNumber = number
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO credit_notes
				(tenant_id, note_number, note_type, customer_id, invoice_id, note_date, reason,
				 currency, customer_name, customer_gstin, subtotal, tax_total, round_off,
				 grand_total, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8,$9,$10,$11,$12,$13,$14,$15) RETURNING id`,
			tenantID, number, req.NoteType, req.CustomerID, invoiceID, noteDate,
			strings.TrimSpace(req.Reason), p.ActiveTenant.Currency, customerName, customerGSTIN,
			subtotal.StringFixed(4), taxTotal.StringFixed(4), roundOff.StringFixed(4),
			total.StringFixed(4), p.User.ID).Scan(&id); err != nil {
			return err
		}
		for i, line := range lines {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO credit_note_lines
					(tenant_id, credit_note_id, description, hsn_code, quantity, unit, unit_rate,
					 tax_rate, taxable_amount, tax_amount, line_total, sort_order)
				VALUES ($1,$2,$3,NULLIF($4,''),$5,$6,$7,$8,$9,$10,$11,$12)`,
				tenantID, id, line.in.Description, line.in.HSNCode, line.qty.String(), line.in.Unit,
				line.rate.StringFixed(4), line.taxRate.String(), line.taxable.StringFixed(4),
				line.tax.StringFixed(4), line.total.StringFixed(4), i); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "credit_note.created", EntityType: "credit_note", EntityID: &id,
			After: map[string]any{"note_number": noteNumber, "note_type": req.NoteType,
				"grand_total": total.StringFixed(4)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	note, err := a.loadCreditNote(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, note, nil)
}

func (a *API) handleGetCreditNote(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	note, err := a.loadCreditNote(r.Context(), p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, note, nil)
}

func recomputeInvoiceStatus(grandTotal, debitTotal, creditTotal, amountPaid decimal.Decimal) string {
	outstanding := grandTotal.Add(debitTotal).Sub(creditTotal).Sub(amountPaid)
	if outstanding.LessThanOrEqual(decimal.Zero) {
		return "paid"
	}
	if amountPaid.GreaterThan(decimal.Zero) {
		return "partially_paid"
	}
	return "issued"
}

func (a *API) handleIssueCreditNote(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.approve") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var noteType, status string
		var invoiceID *string
		var total decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT note_type, status, invoice_id, grand_total FROM credit_notes
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).
			Scan(&noteType, &status, &invoiceID, &total); err != nil {
			return err
		}
		if status != "draft" {
			return invalid("status", "INVALID_TRANSITION", "Only draft notes can be issued.")
		}
		if invoiceID == nil {
			return invalid("invoice_id", "REQUIRED", "Link an invoice before issuing the note.")
		}
		var grandTotal, creditTotal, debitTotal, amountPaid decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT grand_total, credit_total, debit_total, amount_paid FROM sales_invoices
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, *invoiceID).
			Scan(&grandTotal, &creditTotal, &debitTotal, &amountPaid); err != nil {
			return err
		}
		if noteType == "credit" {
			if total.GreaterThan(grandTotal.Add(debitTotal).Sub(creditTotal).Sub(amountPaid)) {
				return invalid("grand_total", "OVER_CREDIT", "Credit note exceeds the invoice outstanding balance.")
			}
			creditTotal = creditTotal.Add(total)
		} else {
			debitTotal = debitTotal.Add(total)
		}
		newStatus := recomputeInvoiceStatus(grandTotal, debitTotal, creditTotal, amountPaid)
		if _, err := tx.Exec(r.Context(), `
			UPDATE sales_invoices SET credit_total=$3, debit_total=$4, status=$5, version=version+1
			WHERE tenant_id=$1 AND id=$2`,
			tenantID, *invoiceID, creditTotal.StringFixed(4), debitTotal.StringFixed(4), newStatus); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE credit_notes SET status='issued', issued_at=now(), version=version+1
			WHERE tenant_id=$1 AND id=$2`, tenantID, id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "credit_note.issued", EntityType: "credit_note", EntityID: &id,
			After: map[string]any{"status": "issued", "invoice_id": *invoiceID,
				"invoice_status": newStatus}, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	note, err := a.loadCreditNote(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, note, nil)
}

func (a *API) handleVoidCreditNote(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.approve") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var noteType, status string
		var invoiceID *string
		var total decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT note_type, status, invoice_id, grand_total FROM credit_notes
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).
			Scan(&noteType, &status, &invoiceID, &total); err != nil {
			return err
		}
		if status != "issued" || invoiceID == nil {
			return invalid("status", "INVALID_TRANSITION", "Only issued notes can be voided.")
		}
		var grandTotal, creditTotal, debitTotal, amountPaid decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT grand_total, credit_total, debit_total, amount_paid FROM sales_invoices
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, *invoiceID).
			Scan(&grandTotal, &creditTotal, &debitTotal, &amountPaid); err != nil {
			return err
		}
		if noteType == "credit" {
			creditTotal = creditTotal.Sub(total)
		} else {
			debitTotal = debitTotal.Sub(total)
		}
		newStatus := recomputeInvoiceStatus(grandTotal, debitTotal, creditTotal, amountPaid)
		if _, err := tx.Exec(r.Context(), `
			UPDATE sales_invoices SET credit_total=$3, debit_total=$4, status=$5, version=version+1
			WHERE tenant_id=$1 AND id=$2`,
			tenantID, *invoiceID, creditTotal.StringFixed(4), debitTotal.StringFixed(4), newStatus); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE credit_notes SET status='void', voided_at=now(), version=version+1
			WHERE tenant_id=$1 AND id=$2`, tenantID, id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "credit_note.voided", EntityType: "credit_note", EntityID: &id,
			Before: map[string]any{"status": "issued"}, After: map[string]any{"status": "void"},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	note, err := a.loadCreditNote(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, note, nil)
}

func (a *API) handleCreditNotePDF(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	note, err := a.loadCreditNote(r.Context(), p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	b := a.pdfBusiness(r, p.ActiveTenant.ID)
	pdf := newDocumentPDF()
	title := "CREDIT NOTE"
	if note.NoteType == "debit" {
		title = "DEBIT NOTE"
	}
	pdfHeader(pdf, b, title, note.NoteNumber)
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(90, 5, "Customer: "+note.CustomerName, "", 0, "L", false, 0, "")
	pdf.CellFormat(90, 5, "Note date: "+note.NoteDate, "", 1, "R", false, 0, "")
	if note.CustomerGSTIN != nil {
		pdf.CellFormat(90, 5, "GSTIN: "+*note.CustomerGSTIN, "", 0, "L", false, 0, "")
	}
	if note.InvoiceNumber != nil {
		pdf.CellFormat(90, 5, "Invoice: "+*note.InvoiceNumber, "", 1, "R", false, 0, "")
	}
	if note.Reason != nil {
		pdf.MultiCell(0, 5, "Reason: "+*note.Reason, "", "L", false)
	}
	pdf.Ln(3)
	widths := []float64{8, 82, 16, 22, 22, 14, 24}
	pdfTableHeader(pdf, []string{"#", "Particulars", "HSN", "Qty", "Rate", "Tax %", "Amount"}, widths)
	for i, line := range note.Lines {
		desc := line.Description
		if len(desc) > 60 {
			desc = desc[:60] + "…"
		}
		values := []string{fmt.Sprintf("%d", i+1), desc, stringValue(line.HSNCode),
			strings.TrimRight(strings.TrimRight(line.Quantity, "0"), ".") + " " + line.Unit,
			pdfMoney(line.UnitRate), line.TaxRate + "%", pdfMoney(line.LineTotal)}
		for j, value := range values {
			align := "L"
			if j >= 3 {
				align = "R"
			}
			pdf.CellFormat(widths[j], 6, value, "B", 0, align, false, 0, "")
		}
		pdf.Ln(-1)
	}
	pdf.Ln(3)
	startY := pdf.GetY()
	pdf.SetFont("Helvetica", "", 9)
	pdf.SetXY(15, startY)
	pdf.MultiCell(105, 5, "Amount in words: "+note.AmountInWords, "", "L", false)
	pdf.SetXY(125, startY)
	totals := [][2]string{{"Subtotal", pdfMoney(note.Subtotal)}, {"Tax", pdfMoney(note.TaxTotal)},
		{"Round-off", pdfMoney(note.RoundOff)}, {"Total", pdfMoney(note.GrandTotal)}}
	pdf.SetX(125)
	for _, row := range totals {
		style := ""
		if row[0] == "Total" {
			style = "B"
		}
		pdf.SetFont("Helvetica", style, 9)
		pdf.CellFormat(35, 6, row[0], "", 0, "L", false, 0, "")
		pdf.CellFormat(35, 6, row[1], "", 1, "R", false, 0, "")
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.pdf"`, note.NoteNumber))
	if err := pdf.Output(w); err != nil {
		a.fail(w, r, err)
	}
}
