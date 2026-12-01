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

type expense struct {
	ID            string     `json:"id"`
	ExpenseNumber string     `json:"expense_number"`
	ExpenseDate   string     `json:"expense_date"`
	Category      string     `json:"category"`
	Vendor        *string    `json:"vendor,omitempty"`
	Description   string     `json:"description"`
	Amount        string     `json:"amount"`
	TaxAmount     string     `json:"tax_amount"`
	Total         string     `json:"total"`
	PaymentMethod string     `json:"payment_method"`
	Reference     *string    `json:"reference,omitempty"`
	Status        string     `json:"status"`
	Notes         *string    `json:"notes,omitempty"`
	ApprovedAt    *time.Time `json:"approved_at,omitempty"`
	PostedAt      *time.Time `json:"posted_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

const expenseSelect = `
	SELECT id, expense_number, expense_date::text, category, vendor, description,
	       amount::text, tax_amount::text, (amount + tax_amount)::text,
	       payment_method, reference, status, notes, approved_at, posted_at, created_at
	FROM expenses`

func scanExpense(row rowScanner) (expense, error) {
	var e expense
	err := row.Scan(&e.ID, &e.ExpenseNumber, &e.ExpenseDate, &e.Category, &e.Vendor,
		&e.Description, &e.Amount, &e.TaxAmount, &e.Total, &e.PaymentMethod,
		&e.Reference, &e.Status, &e.Notes, &e.ApprovedAt, &e.PostedAt, &e.CreatedAt)
	return e, err
}

type expenseCreateRequest struct {
	ExpenseDate   string `json:"expense_date"`
	Category      string `json:"category"`
	Vendor        string `json:"vendor"`
	Description   string `json:"description"`
	Amount        string `json:"amount"`
	TaxAmount     string `json:"tax_amount"`
	PaymentMethod string `json:"payment_method"`
	Reference     string `json:"reference"`
	Notes         string `json:"notes"`
}

func (a *API) handleCreateExpense(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "expenses.create") {
		return
	}
	var req expenseCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	date, err := parseDate(req.ExpenseDate, "expense_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	req.Category = strings.TrimSpace(req.Category)
	req.Description = strings.TrimSpace(req.Description)
	if req.Category == "" || len(req.Category) > 80 {
		a.fail(w, r, invalid("category", "REQUIRED", "Category is required and must be 80 characters or fewer."))
		return
	}
	if req.Description == "" || len(req.Description) > 500 {
		a.fail(w, r, invalid("description", "REQUIRED", "Description is required and must be 500 characters or fewer."))
		return
	}
	if len(req.Vendor) > 200 || len(req.Reference) > 160 {
		a.fail(w, r, invalid("vendor", "TOO_LONG", "Vendor must be 200 and reference 160 characters or fewer."))
		return
	}
	amount, err := parseDecimal(req.Amount, "amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	taxAmount := decimal.Zero
	if strings.TrimSpace(req.TaxAmount) != "" {
		taxAmount, err = parseDecimal(req.TaxAmount, "tax_amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if req.PaymentMethod == "" {
		req.PaymentMethod = "cash"
	}
	switch req.PaymentMethod {
	case "cash", "upi", "bank_transfer", "cheque", "card", "other":
	default:
		a.fail(w, r, invalid("payment_method", "INVALID", "Payment method is not supported."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var expenseID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "expense", "EXP-", 5)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO expenses
				(tenant_id, expense_number, expense_date, category, vendor, description,
				 amount, tax_amount, payment_method, reference, status, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'submitted',$11,$12)
			RETURNING id`,
			tenantID, number, date, req.Category, nullIfEmpty(req.Vendor), req.Description,
			amount.StringFixed(4), taxAmount.StringFixed(4), req.PaymentMethod,
			nullIfEmpty(req.Reference), nullIfEmpty(req.Notes), p.User.ID,
		).Scan(&expenseID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, 'expense.submitted', 'expense', $2, $3)`,
			tenantID, expenseID, map[string]any{"expense_id": expenseID, "amount": amount.StringFixed(2)}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "expense.submitted", EntityType: "expense", EntityID: &expenseID,
			After:         map[string]any{"amount": amount.StringFixed(2), "category": req.Category},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.respondExpense(w, r, tenantID, expenseID, http.StatusCreated)
}

func (a *API) handleListExpenses(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "expenses.view") {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	rows, err := a.pool.Query(r.Context(), expenseSelect+`
		WHERE tenant_id = $1
		  AND ($2 = '' OR status = $2)
		  AND ($3 = '' OR category = $3)
		  AND (NULLIF($4,'')::date IS NULL OR expense_date >= NULLIF($4,'')::date)
		  AND (NULLIF($5,'')::date IS NULL OR expense_date <= NULLIF($5,'')::date)
		ORDER BY expense_date DESC, created_at DESC
		LIMIT 200`, p.ActiveTenant.ID, status, category, from, to)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []expense{}
	total := decimal.Zero
	for rows.Next() {
		e, err := scanExpense(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		total = total.Add(decimal.RequireFromString(e.Total))
		out = append(out, e)
	}
	writeData(w, http.StatusOK, out, map[string]any{"total": moneyString(total)})
}

func (a *API) handleExpenseAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	action := r.PathValue("action")
	permission := map[string]string{
		"approve": "expenses.approve",
		"post":    "expenses.post",
		"reject":  "expenses.approve",
	}[action]
	if permission == "" {
		a.fail(w, r, errNotFound)
		return
	}
	if !requirePermission(w, r, p, permission) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var current string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status FROM expenses WHERE tenant_id = $1 AND id = $2`, tenantID, id).Scan(&current); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, errNotFound)
			return
		}
		a.fail(w, r, err)
		return
	}
	next := ""
	switch action {
	case "approve":
		if current != "submitted" {
			a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Only submitted expenses can be approved."))
			return
		}
		next = "approved"
	case "reject":
		if current != "submitted" {
			a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Only submitted expenses can be rejected."))
			return
		}
		next = "rejected"
	case "post":
		if current != "approved" {
			a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Only approved expenses can be posted."))
			return
		}
		next = "posted"
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		set := "status = $3, version = version + 1"
		args := []any{tenantID, id, next}
		if next == "approved" {
			set += ", approved_by = $4, approved_at = now()"
			args = append(args, p.User.ID)
		} else if next == "posted" {
			set += ", posted_at = now()"
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE expenses SET `+set+` WHERE tenant_id = $1 AND id = $2`, args...); err != nil {
			return err
		}
		event := "expense." + next
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, $2, 'expense', $3, $4)`,
			tenantID, event, id, map[string]any{"expense_id": id, "status": next}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: event, EntityType: "expense", EntityID: &id,
			Before: map[string]any{"status": current}, After: map[string]any{"status": next},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.respondExpense(w, r, tenantID, id, http.StatusOK)
}

func (a *API) respondExpense(w http.ResponseWriter, r *http.Request, tenantID, id string, status int) {
	e, err := scanExpense(a.pool.QueryRow(r.Context(), expenseSelect+`
		WHERE tenant_id = $1 AND id = $2`, tenantID, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, status, e, nil)
}

// ---------------------------------------------------------------------------
// Receivables ageing
// ---------------------------------------------------------------------------

type agingRow struct {
	CustomerID   string `json:"customer_id"`
	CustomerName string `json:"customer_name"`
	Invoices     int    `json:"invoices"`
	Current      string `json:"current"`
	Days1To30    string `json:"days_1_30"`
	Days31To60   string `json:"days_31_60"`
	Days61To90   string `json:"days_61_90"`
	Over90       string `json:"over_90"`
	Total        string `json:"total"`
}

func (a *API) handleReceivablesAging(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT c.id, c.name, count(*),
		       COALESCE(sum(CASE WHEN i.due_date >= CURRENT_DATE THEN i.grand_total + i.debit_total - i.credit_total - i.amount_paid ELSE 0 END),0)::text,
		       COALESCE(sum(CASE WHEN i.due_date < CURRENT_DATE AND i.due_date >= CURRENT_DATE - 30 THEN i.grand_total + i.debit_total - i.credit_total - i.amount_paid ELSE 0 END),0)::text,
		       COALESCE(sum(CASE WHEN i.due_date < CURRENT_DATE - 30 AND i.due_date >= CURRENT_DATE - 60 THEN i.grand_total + i.debit_total - i.credit_total - i.amount_paid ELSE 0 END),0)::text,
		       COALESCE(sum(CASE WHEN i.due_date < CURRENT_DATE - 60 AND i.due_date >= CURRENT_DATE - 90 THEN i.grand_total + i.debit_total - i.credit_total - i.amount_paid ELSE 0 END),0)::text,
		       COALESCE(sum(CASE WHEN i.due_date < CURRENT_DATE - 90 THEN i.grand_total + i.debit_total - i.credit_total - i.amount_paid ELSE 0 END),0)::text,
		       sum(i.grand_total + i.debit_total - i.credit_total - i.amount_paid)::text
		FROM sales_invoices i
		JOIN customers c ON c.tenant_id = i.tenant_id AND c.id = i.customer_id
		WHERE i.tenant_id = $1
		  AND i.status IN ('issued','partially_paid')
		  AND (i.grand_total + i.debit_total - i.credit_total) > i.amount_paid
		GROUP BY c.id, c.name
		ORDER BY sum(i.grand_total + i.debit_total - i.credit_total - i.amount_paid) DESC`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []agingRow{}
	bucket := map[string]decimal.Decimal{
		"current": decimal.Zero, "days_1_30": decimal.Zero, "days_31_60": decimal.Zero,
		"days_61_90": decimal.Zero, "over_90": decimal.Zero, "total": decimal.Zero,
	}
	for rows.Next() {
		var row agingRow
		if err := rows.Scan(&row.CustomerID, &row.CustomerName, &row.Invoices, &row.Current,
			&row.Days1To30, &row.Days31To60, &row.Days61To90, &row.Over90, &row.Total); err != nil {
			a.fail(w, r, err)
			return
		}
		for key, val := range map[string]string{
			"current": row.Current, "days_1_30": row.Days1To30, "days_31_60": row.Days31To60,
			"days_61_90": row.Days61To90, "over_90": row.Over90, "total": row.Total,
		} {
			bucket[key] = bucket[key].Add(decimal.RequireFromString(val))
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"as_of": time.Now().Format("2006-01-02"),
		"buckets": map[string]any{
			"current": moneyString(bucket["current"]), "days_1_30": moneyString(bucket["days_1_30"]),
			"days_31_60": moneyString(bucket["days_31_60"]), "days_61_90": moneyString(bucket["days_61_90"]),
			"over_90": moneyString(bucket["over_90"]), "total": moneyString(bucket["total"]),
		},
		"customers": out,
	}, nil)
}
