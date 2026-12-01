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
	"github.com/sewio/sewio/internal/numbering"
)

type quotationLine struct {
	ID           string `json:"id"`
	Description  string `json:"description"`
	Quantity     string `json:"quantity"`
	Unit         string `json:"unit"`
	UnitRate     string `json:"unit_rate"`
	TaxRate      string `json:"tax_rate"`
	LineSubtotal string `json:"line_subtotal"`
	TaxAmount    string `json:"tax_amount"`
	LineTotal    string `json:"line_total"`
}

type quotation struct {
	ID                   string          `json:"id"`
	QuoteNumber          string          `json:"quote_number"`
	CustomerID           string          `json:"customer_id"`
	CustomerName         string          `json:"customer_name"`
	QuoteDate            string          `json:"quote_date"`
	ValidUntil           string          `json:"valid_until"`
	Status               string          `json:"status"`
	DisplayStatus        string          `json:"display_status"`
	Currency             string          `json:"currency"`
	Subtotal             string          `json:"subtotal"`
	TaxTotal             string          `json:"tax_total"`
	GrandTotal           string          `json:"grand_total"`
	Notes                *string         `json:"notes,omitempty"`
	ConvertedOrderID     *string         `json:"converted_order_id,omitempty"`
	ConvertedOrderNumber *string         `json:"converted_order_number,omitempty"`
	Version              int             `json:"version"`
	CreatedAt            time.Time       `json:"created_at"`
	Lines                []quotationLine `json:"lines,omitempty"`
}

const quotationSelect = `
	SELECT q.id, q.quote_number, q.customer_id, c.name, q.quote_date::text, q.valid_until::text,
	       q.status,
	       CASE WHEN q.status IN ('draft','sent') AND q.valid_until < CURRENT_DATE THEN 'expired' ELSE q.status END,
	       q.currency, q.subtotal::text, q.tax_total::text, q.grand_total::text,
	       q.notes, q.converted_order_id, o.order_number, q.version, q.created_at
	FROM quotations q
	JOIN customers c ON c.tenant_id = q.tenant_id AND c.id = q.customer_id
	LEFT JOIN sales_orders o ON o.tenant_id = q.tenant_id AND o.id = q.converted_order_id`

func scanQuotation(row rowScanner) (quotation, error) {
	var q quotation
	err := row.Scan(&q.ID, &q.QuoteNumber, &q.CustomerID, &q.CustomerName, &q.QuoteDate, &q.ValidUntil,
		&q.Status, &q.DisplayStatus, &q.Currency, &q.Subtotal, &q.TaxTotal, &q.GrandTotal,
		&q.Notes, &q.ConvertedOrderID, &q.ConvertedOrderNumber, &q.Version, &q.CreatedAt)
	return q, err
}

func (a *API) loadQuotationLines(ctx context.Context, tenantID, quotationID string) ([]quotationLine, error) {
	rows, err := a.pool.Query(ctx, `
		SELECT id, description, quantity::text, unit, unit_rate::text, tax_rate::text,
		       line_subtotal::text, tax_amount::text, line_total::text
		FROM quotation_lines WHERE tenant_id = $1 AND quotation_id = $2
		ORDER BY sort_order, created_at`, tenantID, quotationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lines []quotationLine
	for rows.Next() {
		var l quotationLine
		if err := rows.Scan(&l.ID, &l.Description, &l.Quantity, &l.Unit, &l.UnitRate,
			&l.TaxRate, &l.LineSubtotal, &l.TaxAmount, &l.LineTotal); err != nil {
			return nil, err
		}
		lines = append(lines, l)
	}
	return lines, rows.Err()
}

func (a *API) loadQuotation(ctx context.Context, tenantID, id string) (quotation, error) {
	q, err := scanQuotation(a.pool.QueryRow(ctx, quotationSelect+`
		WHERE q.tenant_id = $1 AND q.id = $2`, tenantID, id))
	if err != nil {
		return quotation{}, err
	}
	q.Lines, err = a.loadQuotationLines(ctx, tenantID, id)
	return q, err
}

type quotationCreateRequest struct {
	CustomerID string           `json:"customer_id"`
	QuoteDate  string           `json:"quote_date"`
	ValidUntil string           `json:"valid_until"`
	Notes      string           `json:"notes"`
	Lines      []orderLineInput `json:"lines"`
}

func (a *API) handleCreateQuotation(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quotations.create") {
		return
	}
	var req quotationCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.CustomerID); err != nil {
		a.fail(w, r, invalid("customer_id", "INVALID", "Select a valid customer."))
		return
	}
	quoteDate, err := parseDate(req.QuoteDate, "quote_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	validUntil, err := parseDate(req.ValidUntil, "valid_until")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if validUntil.Before(quoteDate) {
		a.fail(w, r, invalid("valid_until", "DATE_ORDER", "Validity must not precede the quote date."))
		return
	}
	if len(req.Lines) == 0 || len(req.Lines) > 50 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "A quotation needs between 1 and 50 lines."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var customerName string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT name FROM customers WHERE tenant_id = $1 AND id = $2 AND status = 'active'`,
		tenantID, req.CustomerID).Scan(&customerName); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, invalid("customer_id", "NOT_FOUND", "Customer was not found."))
			return
		}
		a.fail(w, r, err)
		return
	}

	type computed struct {
		in       orderLineInput
		qty      decimal.Decimal
		rate     decimal.Decimal
		taxRate  decimal.Decimal
		subtotal decimal.Decimal
		tax      decimal.Decimal
		total    decimal.Decimal
	}
	var lines []computed
	subtotal := decimal.Zero
	taxTotal := decimal.Zero
	for _, in := range req.Lines {
		in.Description = strings.TrimSpace(in.Description)
		if in.Description == "" || len(in.Description) > 500 {
			a.fail(w, r, invalid("lines", "INVALID", "Each line needs a description of 500 characters or fewer."))
			return
		}
		if in.Unit == "" {
			in.Unit = "pcs"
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
		}
		lineSubtotal := qty.Mul(rate)
		tax := lineSubtotal.Mul(taxRate).Div(decimal.NewFromInt(100))
		total := lineSubtotal.Add(tax)
		subtotal = subtotal.Add(lineSubtotal)
		taxTotal = taxTotal.Add(tax)
		lines = append(lines, computed{in: in, qty: qty, rate: rate, taxRate: taxRate, subtotal: lineSubtotal, tax: tax, total: total})
	}
	grandTotal := subtotal.Add(taxTotal)

	var quotationID, quoteNumber string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "quotation", "QUO-", 5)
		if err != nil {
			return err
		}
		quoteNumber = number
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO quotations
				(tenant_id, quote_number, customer_id, quote_date, valid_until, status, currency,
				 subtotal, tax_total, grand_total, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,'draft',$6,$7,$8,$9,$10,$11)
			RETURNING id`,
			tenantID, number, req.CustomerID, quoteDate, validUntil, p.ActiveTenant.Currency,
			subtotal.StringFixed(4), taxTotal.StringFixed(4), grandTotal.StringFixed(4),
			nullIfEmpty(req.Notes), p.User.ID,
		).Scan(&quotationID); err != nil {
			return err
		}
		for i, l := range lines {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO quotation_lines
					(tenant_id, quotation_id, description, quantity, unit, unit_rate, tax_rate,
					 line_subtotal, tax_amount, line_total, sort_order)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
				tenantID, quotationID, l.in.Description, l.qty.String(), l.in.Unit,
				l.rate.String(), l.taxRate.String(), l.subtotal.StringFixed(4),
				l.tax.StringFixed(4), l.total.StringFixed(4), i,
			); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "quotation.created", EntityType: "quotation", EntityID: &quotationID,
			After:         map[string]any{"quote_number": quoteNumber, "grand_total": grandTotal.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	q, err := a.loadQuotation(r.Context(), tenantID, quotationID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, q, nil)
}

func (a *API) handleListQuotations(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quotations.view") {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	customerID := strings.TrimSpace(r.URL.Query().Get("customer_id"))
	rows, err := a.pool.Query(r.Context(), quotationSelect+`
		WHERE q.tenant_id = $1
		  AND ($2 = '' OR q.status = $2)
		  AND (NULLIF($3,'')::uuid IS NULL OR q.customer_id = NULLIF($3,'')::uuid)
		ORDER BY q.created_at DESC, q.id DESC
		LIMIT 100`, p.ActiveTenant.ID, status, customerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []quotation{}
	for rows.Next() {
		q, err := scanQuotation(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, q)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleGetQuotation(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quotations.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	q, err := a.loadQuotation(r.Context(), p.ActiveTenant.ID, id)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, q, nil)
}

func (a *API) handleQuotationAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quotations.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	action := r.PathValue("action")
	var next string
	var allowed []string
	switch action {
	case "send":
		next, allowed = "sent", []string{"draft"}
	case "accept":
		next, allowed = "accepted", []string{"sent"}
	case "reject":
		next, allowed = "rejected", []string{"sent"}
	default:
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var current string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status FROM quotations WHERE tenant_id = $1 AND id = $2`, tenantID, id).Scan(&current); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, errNotFound)
			return
		}
		a.fail(w, r, err)
		return
	}
	ok := false
	for _, s := range allowed {
		if current == s {
			ok = true
		}
	}
	if !ok {
		a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Quotation cannot move to "+next+" from "+current+"."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE quotations SET status = $3, version = version + 1 WHERE tenant_id = $1 AND id = $2`,
			tenantID, id, next); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "quotation." + next, EntityType: "quotation", EntityID: &id,
			Before: map[string]any{"status": current}, After: map[string]any{"status": next},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	q, err := a.loadQuotation(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, q, nil)
}

type convertQuoteRequest struct {
	ReceivedDate         string `json:"received_date"`
	PromisedDeliveryDate string `json:"promised_delivery_date"`
}

func (a *API) handleConvertQuotation(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quotations.edit") || !requirePermission(w, r, p, "orders.create") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req convertQuoteRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	received, err := parseDate(req.ReceivedDate, "received_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	promised, err := parseDate(req.PromisedDeliveryDate, "promised_delivery_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if promised.Before(received) {
		a.fail(w, r, invalid("promised_delivery_date", "DATE_ORDER", "Delivery date must not precede the received date."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var orderID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var (
			customerID  string
			status      string
			subtotal    decimal.Decimal
			taxTotal    decimal.Decimal
			grandTotal  decimal.Decimal
			convertedID *string
			notes       *string
		)
		if err := tx.QueryRow(r.Context(), `
			SELECT customer_id, status, subtotal, tax_total, grand_total, converted_order_id, notes
			FROM quotations WHERE tenant_id = $1 AND id = $2 FOR UPDATE`,
			tenantID, id).Scan(&customerID, &status, &subtotal, &taxTotal, &grandTotal, &convertedID, &notes); err != nil {
			return err
		}
		if status == "converted" && convertedID != nil {
			orderID = *convertedID
			return nil
		}
		if status == "rejected" || status == "expired" || status == "cancelled" {
			return invalid("status", "INVALID_STATE", "This quotation cannot be converted.")
		}
		number, err := numbering.Next(r.Context(), tx, tenantID, "order", "ORD-", 5)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO sales_orders
				(tenant_id, order_number, customer_id, received_date, promised_delivery_date,
				 status, priority, currency, subtotal, tax_total, grand_total, notes, created_by, updated_by)
			VALUES ($1,$2,$3,$4,$5,'confirmed','normal',$6,$7,$8,$9,$10,$11,$11)
			RETURNING id`,
			tenantID, number, customerID, received, promised, p.ActiveTenant.Currency,
			subtotal.StringFixed(4), taxTotal.StringFixed(4), grandTotal.StringFixed(4), notes, p.User.ID,
		).Scan(&orderID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO sales_order_lines
				(tenant_id, order_id, description, quantity, unit, unit_rate, tax_rate,
				 line_subtotal, tax_amount, line_total, sort_order)
			SELECT tenant_id, $3, description, quantity, unit, unit_rate, tax_rate,
			       line_subtotal, tax_amount, line_total, sort_order
			FROM quotation_lines WHERE tenant_id = $1 AND quotation_id = $2`,
			tenantID, id, orderID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE quotations SET status = 'converted', converted_order_id = $3, version = version + 1
			WHERE tenant_id = $1 AND id = $2`, tenantID, id, orderID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, 'order.created', 'sales_order', $2, $3)`,
			tenantID, orderID, map[string]any{"order_id": orderID, "from_quotation": id}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "quotation.converted", EntityType: "quotation", EntityID: &id,
			After: map[string]any{"order_id": orderID}, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	order, err := a.loadOrder(r.Context(), tenantID, orderID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, order, nil)
}
