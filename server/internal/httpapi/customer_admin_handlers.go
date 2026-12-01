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
)

var customerReferenceTables = []string{
	"customer_addresses",
	"customer_contacts",
	"customer_receipts",
	"customer_returns",
	"quotations",
	"sales_invoices",
	"sales_orders",
	"credit_notes",
	"customer_prices",
}

func (a *API) handleMergeCustomers(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.edit") {
		return
	}
	targetID := r.PathValue("id")
	if _, err := uuid.Parse(targetID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		SourceCustomerID string `json:"source_customer_id"`
		Reason           string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.SourceCustomerID); err != nil || req.SourceCustomerID == targetID {
		a.fail(w, r, invalid("source_customer_id", "INVALID", "Select a different source customer."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var targetName, sourceName, sourceStatus string
	if err := a.pool.QueryRow(r.Context(), `SELECT name, status FROM customers WHERE tenant_id=$1 AND id=$2`,
		tenantID, targetID).Scan(&targetName, &sourceStatus); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if err := a.pool.QueryRow(r.Context(), `SELECT name, status FROM customers WHERE tenant_id=$1 AND id=$2`,
		tenantID, req.SourceCustomerID).Scan(&sourceName, &sourceStatus); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	moved := map[string]int{}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		for _, table := range customerReferenceTables {
			tag, err := tx.Exec(r.Context(), fmt.Sprintf(`
				UPDATE %s SET customer_id=$3 WHERE tenant_id=$1 AND customer_id=$2`, table),
				tenantID, req.SourceCustomerID, targetID)
			if err != nil {
				return err
			}
			moved[table] = int(tag.RowsAffected())
		}
		note := "Merged into " + targetName + " (" + targetID + ")"
		if reason := strings.TrimSpace(req.Reason); reason != "" {
			note += ": " + reason
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE customers
			SET status='inactive', merged_into_customer_id=$3::uuid, archived_at=now(),
			    archived_reason=$4, notes=COALESCE(notes || E'\n', '') || $4,
			    version=version+1, updated_by=$5
			WHERE tenant_id=$1 AND id=$2`, tenantID, req.SourceCustomerID, targetID, note, p.User.ID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "customer.merged", EntityType: "customer", EntityID: &targetID,
			Before: map[string]any{"source_customer_id": req.SourceCustomerID, "source_name": sourceName},
			After:  map[string]any{"target_name": targetName, "moved": moved},
			Reason: req.Reason, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"target_customer_id": targetID, "target_name": targetName,
		"source_customer_id": req.SourceCustomerID, "source_name": sourceName,
		"status": "merged", "moved": moved,
	}, nil)
}

func (a *API) handleArchiveCustomer(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := decodeOptionalJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var openOrders, openInvoices int
	if err := a.pool.QueryRow(r.Context(), `
		SELECT
			(SELECT count(*) FROM sales_orders WHERE tenant_id=$1 AND customer_id=$2
			   AND status NOT IN ('delivered','cancelled','closed')),
			(SELECT count(*) FROM sales_invoices WHERE tenant_id=$1 AND customer_id=$2
			   AND status IN ('issued','partially_paid') AND (grand_total + debit_total - credit_total) > amount_paid)`,
		tenantID, id).Scan(&openOrders, &openInvoices); err != nil {
		a.fail(w, r, err)
		return
	}
	if openOrders > 0 || openInvoices > 0 {
		a.fail(w, r, invalid("customer", "HAS_OPEN_ACTIVITY",
			"Customer has open orders or receivables and cannot be archived."))
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE customers SET status='inactive', archived_at=now(), archived_reason=NULLIF($3,''),
		       version=version+1, updated_by=$4
		WHERE tenant_id=$1 AND id=$2 AND status='active'`, tenantID, id, strings.TrimSpace(req.Reason), p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, invalid("status", "INVALID_STATE", "Customer is already inactive."))
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "archived"}, nil)
}

func (a *API) handleUnarchiveCustomer(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE customers SET status='active', archived_at=NULL, archived_reason=NULL,
		       merged_into_customer_id=NULL, version=version+1, updated_by=$3
		WHERE tenant_id=$1 AND id=$2 AND status='inactive'`, p.ActiveTenant.ID, id, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "active"}, nil)
}

type statementEntry struct {
	EntryDate   string `json:"entry_date"`
	EntryType   string `json:"entry_type"`
	Reference   string `json:"reference"`
	Description string `json:"description"`
	Debit       string `json:"debit"`
	Credit      string `json:"credit"`
	Balance     string `json:"balance"`
}

type customerStatement struct {
	Customer       map[string]any   `json:"customer"`
	From           string           `json:"from"`
	To             string           `json:"to"`
	OpeningBalance string           `json:"opening_balance"`
	TotalInvoiced  string           `json:"total_invoiced"`
	TotalReceived  string           `json:"total_received"`
	TotalCredits   string           `json:"total_credits"`
	TotalDebits    string           `json:"total_debits"`
	ClosingBalance string           `json:"closing_balance"`
	Entries        []statementEntry `json:"entries"`
}

func (a *API) loadCustomerStatement(ctx context.Context, tenantID, id, from, to string) (customerStatement, error) {
	var st customerStatement
	st.From, st.To = from, to
	var name, code, status string
	if err := a.pool.QueryRow(ctx, `SELECT name, code, status FROM customers WHERE tenant_id=$1 AND id=$2`,
		tenantID, id).Scan(&name, &code, &status); err != nil {
		return st, err
	}
	st.Customer = map[string]any{"id": id, "name": name, "code": code, "status": status}

	opening := decimal.Zero
	if err := a.pool.QueryRow(ctx, `
		SELECT
			COALESCE((SELECT sum(grand_total) FROM sales_invoices
			          WHERE tenant_id=$1 AND customer_id=$2 AND invoice_date < $3
			            AND status NOT IN ('draft','void')),0)
		  - COALESCE((SELECT sum(amount) FROM customer_receipts
			          WHERE tenant_id=$1 AND customer_id=$2 AND receipt_date < $3
			            AND status='posted'),0)
		  - COALESCE((SELECT sum(grand_total) FROM credit_notes
			          WHERE tenant_id=$1 AND customer_id=$2 AND note_date < $3
			            AND status='issued' AND note_type='credit'),0)
		  + COALESCE((SELECT sum(grand_total) FROM credit_notes
			          WHERE tenant_id=$1 AND customer_id=$2 AND note_date < $3
			            AND status='issued' AND note_type='debit'),0)`,
		tenantID, id, from).Scan(&opening); err != nil {
		return st, err
	}

	rows, err := a.pool.Query(ctx, `
		SELECT entry_date::text, entry_type, reference, description, debit::text, credit::text
		FROM (
			SELECT invoice_date AS entry_date, 'invoice' AS entry_type, invoice_number AS reference,
			       'Invoice' AS description, grand_total AS debit, 0::numeric AS credit
			FROM sales_invoices
			WHERE tenant_id=$1 AND customer_id=$2 AND invoice_date BETWEEN $3 AND $4
			  AND status NOT IN ('draft','void')
			UNION ALL
			SELECT receipt_date, 'receipt', receipt_number, COALESCE(reference,'Payment received'),
			       0, amount
			FROM customer_receipts
			WHERE tenant_id=$1 AND customer_id=$2 AND receipt_date BETWEEN $3 AND $4
			  AND status='posted'
			UNION ALL
			SELECT note_date, note_type || '_note', note_number, COALESCE(reason, 'Note'),
			       CASE WHEN note_type='debit' THEN grand_total ELSE 0 END,
			       CASE WHEN note_type='credit' THEN grand_total ELSE 0 END
			FROM credit_notes
			WHERE tenant_id=$1 AND customer_id=$2 AND note_date BETWEEN $3 AND $4
			  AND status='issued'
		) entries ORDER BY entry_date, entry_type, reference`, tenantID, id, from, to)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	balance := opening
	st.Entries = []statementEntry{}
	invoiced, received, credits, debits := decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero
	for rows.Next() {
		var e statementEntry
		var debit, credit decimal.Decimal
		if err := rows.Scan(&e.EntryDate, &e.EntryType, &e.Reference, &e.Description, &debit, &credit); err != nil {
			return st, err
		}
		balance = balance.Add(debit).Sub(credit)
		e.Debit = moneyString(debit)
		e.Credit = moneyString(credit)
		e.Balance = moneyString(balance)
		invoiced = invoiced.Add(debit)
		if e.EntryType == "receipt" {
			received = received.Add(credit)
		}
		if strings.HasPrefix(e.EntryType, "credit") {
			credits = credits.Add(credit)
		}
		if strings.HasPrefix(e.EntryType, "debit") {
			debits = debits.Add(debit)
		}
		st.Entries = append(st.Entries, e)
	}
	st.OpeningBalance = moneyString(opening)
	st.ClosingBalance = moneyString(balance)
	st.TotalInvoiced = moneyString(invoiced)
	st.TotalReceived = moneyString(received)
	st.TotalCredits = moneyString(credits)
	st.TotalDebits = moneyString(debits)
	return st, rows.Err()
}

func (a *API) handleCustomerStatement(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	from, to := strings.TrimSpace(r.URL.Query().Get("from")), strings.TrimSpace(r.URL.Query().Get("to"))
	if from == "" {
		from = time.Now().AddDate(0, 0, -90).Format("2006-01-02")
	}
	if to == "" {
		to = time.Now().Format("2006-01-02")
	}
	if _, err := parseDate(from, "from"); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := parseDate(to, "to"); err != nil {
		a.fail(w, r, err)
		return
	}
	if to < from {
		a.fail(w, r, invalid("to", "DATE_ORDER", "To date must not precede from date."))
		return
	}
	st, err := a.loadCustomerStatement(r.Context(), p.ActiveTenant.ID, id, from, to)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, st, nil)
}

func (a *API) handleCustomerStatementPDF(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	from, to := strings.TrimSpace(r.URL.Query().Get("from")), strings.TrimSpace(r.URL.Query().Get("to"))
	if from == "" {
		from = time.Now().AddDate(0, 0, -90).Format("2006-01-02")
	}
	if to == "" {
		to = time.Now().Format("2006-01-02")
	}
	st, err := a.loadCustomerStatement(r.Context(), p.ActiveTenant.ID, id, from, to)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	b := a.pdfBusiness(r, p.ActiveTenant.ID)
	pdf := newDocumentPDF()
	pdfHeader(pdf, b, "CUSTOMER STATEMENT", st.Customer["code"].(string))
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(0, 5, "Customer: "+st.Customer["name"].(string), "", 1, "L", false, 0, "")
	pdf.CellFormat(0, 5, "Period: "+from+" to "+to, "", 1, "L", false, 0, "")
	pdf.CellFormat(0, 5, "Opening balance: "+pdfMoney(st.OpeningBalance), "", 1, "L", false, 0, "")
	pdf.Ln(3)
	widths := []float64{22, 40, 24, 60, 24, 24, 24}
	pdfTableHeader(pdf, []string{"Date", "Reference", "Type", "Description", "Debit", "Credit", "Balance"}, widths)
	for _, e := range st.Entries {
		desc := e.Description
		if len(desc) > 40 {
			desc = desc[:40] + "…"
		}
		values := []string{e.EntryDate, e.Reference, strings.ReplaceAll(e.EntryType, "_", " "), desc,
			pdfMoney(e.Debit), pdfMoney(e.Credit), pdfMoney(e.Balance)}
		for i, value := range values {
			align := "L"
			if i >= 4 {
				align = "R"
			}
			pdf.CellFormat(widths[i], 6, value, "B", 0, align, false, 0, "")
		}
		pdf.Ln(-1)
	}
	pdf.Ln(4)
	pdf.SetFont("Helvetica", "B", 10)
	pdf.CellFormat(0, 6, "Closing balance: "+pdfMoney(st.ClosingBalance), "", 1, "R", false, 0, "")
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="statement-%s.pdf"`, st.Customer["code"].(string)))
	if err := pdf.Output(w); err != nil {
		a.fail(w, r, err)
	}
}

type customerPrice struct {
	ID            string  `json:"id"`
	CustomerID    string  `json:"customer_id"`
	ProductID     string  `json:"product_id"`
	ProductSKU    string  `json:"product_sku"`
	ProductName   string  `json:"product_name"`
	Price         string  `json:"price"`
	Currency      string  `json:"currency"`
	MinQuantity   string  `json:"min_quantity"`
	EffectiveFrom *string `json:"effective_from,omitempty"`
	EffectiveTo   *string `json:"effective_to,omitempty"`
}

func (a *API) handleListCustomerPrices(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.view") {
		return
	}
	customerID := r.PathValue("id")
	if _, err := uuid.Parse(customerID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT cp.id, cp.customer_id, cp.product_id, pr.sku, pr.name, cp.price::text, cp.currency,
		       cp.min_quantity::text, cp.effective_from::text, cp.effective_to::text
		FROM customer_prices cp
		JOIN products pr ON pr.tenant_id=cp.tenant_id AND pr.id=cp.product_id
		WHERE cp.tenant_id=$1 AND cp.customer_id=$2 ORDER BY pr.name, cp.min_quantity`,
		p.ActiveTenant.ID, customerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []customerPrice{}
	for rows.Next() {
		var cp customerPrice
		if err := rows.Scan(&cp.ID, &cp.CustomerID, &cp.ProductID, &cp.ProductSKU, &cp.ProductName,
			&cp.Price, &cp.Currency, &cp.MinQuantity, &cp.EffectiveFrom, &cp.EffectiveTo); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, cp)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateCustomerPrice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.edit") {
		return
	}
	customerID := r.PathValue("id")
	if _, err := uuid.Parse(customerID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		ProductID     string `json:"product_id"`
		Price         string `json:"price"`
		Currency      string `json:"currency"`
		MinQuantity   string `json:"min_quantity"`
		EffectiveFrom string `json:"effective_from"`
		EffectiveTo   string `json:"effective_to"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.ProductID); err != nil {
		a.fail(w, r, invalid("product_id", "INVALID", "Select a valid product."))
		return
	}
	price, err := parseDecimal(req.Price, "price", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	minQty := decimal.NewFromInt(1)
	if strings.TrimSpace(req.MinQuantity) != "" {
		minQty, err = parseDecimal(req.MinQuantity, "min_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	var from, to *time.Time
	if req.EffectiveFrom != "" {
		d, err := parseDate(req.EffectiveFrom, "effective_from")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		from = &d
	}
	if req.EffectiveTo != "" {
		d, err := parseDate(req.EffectiveTo, "effective_to")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		to = &d
	}
	tenantID := p.ActiveTenant.ID
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM products WHERE tenant_id=$1 AND id=$2)`,
		tenantID, req.ProductID).Scan(&exists); err != nil || !exists {
		a.fail(w, r, invalid("product_id", "NOT_FOUND", "Product was not found."))
		return
	}
	currency := strings.TrimSpace(req.Currency)
	if currency == "" {
		currency = p.ActiveTenant.Currency
	}
	var id string
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO customer_prices
			(tenant_id, customer_id, product_id, price, currency, min_quantity, effective_from, effective_to, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		tenantID, customerID, req.ProductID, price.StringFixed(4), currency, minQty.String(),
		from, to, p.User.ID).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleDeleteCustomerPrice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.edit") {
		return
	}
	customerID := r.PathValue("id")
	priceID := r.PathValue("priceID")
	if _, err := uuid.Parse(customerID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if _, err := uuid.Parse(priceID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM customer_prices WHERE tenant_id=$1 AND customer_id=$2 AND id=$3`,
		p.ActiveTenant.ID, customerID, priceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
