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
)

func (a *API) handleListAdvances(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	customerID := strings.TrimSpace(r.URL.Query().Get("customer_id"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT r.id, r.receipt_number, r.customer_id::text, c.name, r.receipt_date::text,
		       r.amount::text, COALESCE(sum(al.amount),0)::text,
		       (r.amount - COALESCE(sum(al.amount),0))::text, r.is_advance
		FROM customer_receipts r
		JOIN customers c ON c.tenant_id=r.tenant_id AND c.id=r.customer_id
		LEFT JOIN receipt_allocations al ON al.tenant_id=r.tenant_id AND al.receipt_id=r.id
		WHERE r.tenant_id=$1 AND r.status='posted'
		  AND (NULLIF($2,'')::uuid IS NULL OR r.customer_id=NULLIF($2,'')::uuid)
		GROUP BY r.id, r.receipt_number, r.customer_id, c.name, r.receipt_date, r.amount, r.is_advance
		HAVING (r.amount - COALESCE(sum(al.amount),0)) > 0
		ORDER BY r.receipt_date DESC, r.created_at DESC LIMIT 200`, p.ActiveTenant.ID, customerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, number, customer, name, date, amount, allocated, available string
		var isAdvance bool
		if err := rows.Scan(&id, &number, &customer, &name, &date, &amount, &allocated, &available, &isAdvance); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "receipt_number": number,
			"customer_id": customer, "customer_name": name, "receipt_date": date,
			"amount": amount, "allocated": allocated, "available": available, "is_advance": isAdvance})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleApplyAdvance(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.post") {
		return
	}
	receiptID := r.PathValue("id")
	if _, err := uuid.Parse(receiptID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		InvoiceID string `json:"invoice_id"`
		Amount    string `json:"amount"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.InvoiceID); err != nil {
		a.fail(w, r, invalid("invoice_id", "INVALID", "Select a valid invoice."))
		return
	}
	amount, err := parseDecimal(req.Amount, "amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var applied decimal.Decimal
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var customerID, receiptStatus string
		var receiptAmount decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT customer_id::text, status, amount FROM customer_receipts
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, receiptID).
			Scan(&customerID, &receiptStatus, &receiptAmount); err != nil {
			return err
		}
		if receiptStatus != "posted" {
			return invalid("receipt", "INVALID_STATE", "Only posted receipts can fund an invoice.")
		}
		var allocated decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(sum(amount),0) FROM receipt_allocations
			WHERE tenant_id=$1 AND receipt_id=$2`, tenantID, receiptID).Scan(&allocated); err != nil {
			return err
		}
		available := receiptAmount.Sub(allocated)
		if amount.GreaterThan(available) {
			return invalid("amount", "OVER_ALLOCATED", "Amount exceeds the unapplied advance balance.")
		}
		var status string
		var grandTotal, creditTotal, debitTotal, amountPaid decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT status, grand_total, credit_total, debit_total, amount_paid
			FROM sales_invoices WHERE tenant_id=$1 AND id=$2 AND customer_id=$3 FOR UPDATE`,
			tenantID, req.InvoiceID, customerID).Scan(&status, &grandTotal, &creditTotal, &debitTotal, &amountPaid); err != nil {
			if err == pgx.ErrNoRows {
				return invalid("invoice_id", "NOT_FOUND", "The invoice does not belong to this customer.")
			}
			return err
		}
		if status != "issued" && status != "partially_paid" {
			return invalid("invoice_id", "INVALID_STATE", "Only issued or partially paid invoices can receive an advance.")
		}
		outstanding := grandTotal.Add(debitTotal).Sub(creditTotal).Sub(amountPaid)
		if amount.GreaterThan(outstanding) {
			return invalid("amount", "OVER_ALLOCATED", "Amount exceeds the invoice outstanding balance.")
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO receipt_allocations (tenant_id, receipt_id, invoice_id, amount)
			VALUES ($1,$2,$3,$4)`, tenantID, receiptID, req.InvoiceID, amount.StringFixed(4)); err != nil {
			return err
		}
		newPaid := amountPaid.Add(amount)
		newStatus := "partially_paid"
		if newPaid.GreaterThanOrEqual(grandTotal.Add(debitTotal).Sub(creditTotal)) {
			newStatus = "paid"
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE sales_invoices SET amount_paid=$3, status=$4, version=version+1
			WHERE tenant_id=$1 AND id=$2`, tenantID, req.InvoiceID, newPaid.StringFixed(4), newStatus); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'payment.advance_applied','customer_receipt',$2,$3)`,
			tenantID, receiptID, map[string]any{"receipt_id": receiptID, "invoice_id": req.InvoiceID,
				"amount": amount.StringFixed(2)}); err != nil {
			return err
		}
		applied = newPaid
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "payment.advance_applied", EntityType: "customer_receipt", EntityID: &receiptID,
			After: map[string]any{"invoice_id": req.InvoiceID, "amount": amount.StringFixed(2),
				"invoice_paid": newPaid.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"receipt_id": receiptID, "invoice_id": req.InvoiceID,
		"applied": amount.StringFixed(2), "invoice_paid": applied.StringFixed(2)}, nil)
}

var _ = time.Now
