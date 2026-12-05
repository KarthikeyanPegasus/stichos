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

type paymentRefund struct {
	ID               string     `json:"id"`
	PaymentAttemptID string     `json:"payment_attempt_id"`
	InvoiceID        *string    `json:"invoice_id,omitempty"`
	CustomerID       *string    `json:"customer_id,omitempty"`
	Amount           string     `json:"amount"`
	Currency         string     `json:"currency"`
	Reason           string     `json:"reason"`
	Status           string     `json:"status"`
	Provider         *string    `json:"provider,omitempty"`
	ProviderRefundID *string    `json:"provider_refund_id,omitempty"`
	ErrorMessage     *string    `json:"error_message,omitempty"`
	ProcessedAt      *time.Time `json:"processed_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
}

func (a *API) handleListPaymentRefunds(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	invoiceID := strings.TrimSpace(r.URL.Query().Get("invoice_id"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, payment_attempt_id, invoice_id::text, customer_id::text, amount::text, currency,
		       reason, status, provider, provider_refund_id, error_message, processed_at, created_at
		FROM payment_refunds
		WHERE tenant_id=$1 AND (NULLIF($2,'')::uuid IS NULL OR invoice_id=NULLIF($2,'')::uuid)
		ORDER BY created_at DESC LIMIT 100`, p.ActiveTenant.ID, invoiceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []paymentRefund{}
	for rows.Next() {
		var item paymentRefund
		if err := rows.Scan(&item.ID, &item.PaymentAttemptID, &item.InvoiceID, &item.CustomerID,
			&item.Amount, &item.Currency, &item.Reason, &item.Status, &item.Provider,
			&item.ProviderRefundID, &item.ErrorMessage, &item.ProcessedAt, &item.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreatePaymentRefund(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.post") {
		return
	}
	var req struct {
		PaymentAttemptID string `json:"payment_attempt_id"`
		Amount           string `json:"amount"`
		Reason           string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.PaymentAttemptID); err != nil {
		a.fail(w, r, invalid("payment_attempt_id", "INVALID", "Select a valid payment attempt."))
		return
	}
	amount, err := parseDecimal(req.Amount, "amount", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var invoiceID, customerID, currency, status, attemptAmount, refunded string
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(invoice_id::text,''), currency, status, amount::text, refunded_amount::text
			FROM payment_attempts
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, req.PaymentAttemptID).
			Scan(&invoiceID, &currency, &status, &attemptAmount, &refunded); err != nil {
			return err
		}
		if invoiceID != "" {
			_ = tx.QueryRow(r.Context(), `
				SELECT customer_id::text FROM sales_invoices WHERE tenant_id=$1 AND id=$2`,
				tenantID, invoiceID).Scan(&customerID)
		}
		if status != "paid" {
			return invalid("payment_attempt_id", "INVALID_STATE", "Only paid payment attempts can be refunded.")
		}
		available := decimal.RequireFromString(attemptAmount).Sub(decimal.RequireFromString(refunded))
		if amount.GreaterThan(available) {
			return invalid("amount", "OUT_OF_RANGE", "Refund exceeds the unrefunded amount.")
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO payment_refunds
				(tenant_id, payment_attempt_id, invoice_id, customer_id, amount, currency, reason, requested_by)
			VALUES ($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,$5,$6,$7,$8) RETURNING id`,
			tenantID, req.PaymentAttemptID, invoiceID, customerID, amount.StringFixed(4), currency,
			strings.TrimSpace(req.Reason), p.User.ID).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE payment_attempts SET refunded_amount=refunded_amount+$3
			WHERE tenant_id=$1 AND id=$2`, tenantID, req.PaymentAttemptID, amount.StringFixed(4)); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "payment.refund_requested", EntityType: "payment_refund", EntityID: &id,
			After:         map[string]any{"amount": amount.StringFixed(2), "invoice_id": invoiceID},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleSubmitPaymentRefund(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.post") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var provider string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT provider FROM tenant_integrations
		WHERE tenant_id=$1 AND category='payment' AND enabled ORDER BY provider LIMIT 1`, tenantID).
		Scan(&provider); err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "PAYMENT_PROVIDER_NOT_CONFIGURED",
			"Connect a payment provider before submitting refunds.")
		return
	}
	var status string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status FROM payment_refunds WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&status); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if status != "pending" {
		writeError(w, r, http.StatusConflict, "REFUND_NOT_PENDING", "Only pending refunds can be submitted.")
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE payment_refunds SET status='submitted', provider=$3, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, provider); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'payment.refund.requested','payment_refund',$2,$3)`,
			tenantID, id, map[string]any{"refund_id": id, "provider": provider}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "payment.refund_submitted", EntityType: "payment_refund", EntityID: &id,
			After: map[string]any{"provider": provider}, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusAccepted, map[string]string{"status": "submitted", "provider": provider}, nil)
}

func (a *API) handleCompletePaymentRefund(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.post") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Status           string `json:"status"`
		ProviderRefundID string `json:"provider_refund_id"`
		Error            string `json:"error"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Status != "processed" && req.Status != "failed" {
		a.fail(w, r, invalid("status", "INVALID", "Status must be processed or failed."))
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var attemptID, invoiceID, status, currency string
		var amount decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT payment_attempt_id::text, COALESCE(invoice_id::text,''), status, amount, currency
			FROM payment_refunds WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, id).Scan(&attemptID, &invoiceID, &status, &amount, &currency); err != nil {
			return err
		}
		if status != "pending" && status != "submitted" {
			return invalid("status", "INVALID_TRANSITION", "This refund is already final.")
		}
		if req.Status == "processed" && invoiceID != "" {
			if _, err := tx.Exec(r.Context(), `
				UPDATE sales_invoices
				SET amount_paid=GREATEST(amount_paid - $3, 0),
				    status=CASE WHEN amount_paid - $3 <= 0 THEN 'issued' ELSE 'partially_paid' END,
				    version=version+1, updated_at=now()
				WHERE tenant_id=$1 AND id=$2`, tenantID, invoiceID, amount.StringFixed(4)); err != nil {
				return err
			}
		}
		if req.Status == "failed" {
			if _, err := tx.Exec(r.Context(), `
				UPDATE payment_attempts SET refunded_amount=GREATEST(refunded_amount - $3, 0)
				WHERE tenant_id=$1 AND id=$2`, tenantID, attemptID, amount.StringFixed(4)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE payment_refunds
			SET status=$3, provider_refund_id=NULLIF($4,''), error_message=NULLIF($5,''),
			    processed_by=$6, processed_at=now(), updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, req.Status, req.ProviderRefundID,
			req.Error, p.User.ID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "payment.refund_" + req.Status, EntityType: "payment_refund", EntityID: &id,
			After:         map[string]any{"amount": amount.StringFixed(2), "invoice_id": invoiceID},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": req.Status}, nil)
}

func (a *API) handleListInvoicePaymentAttempts(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	invoiceID := r.PathValue("id")
	if _, err := uuid.Parse(invoiceID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, provider, amount::text, refunded_amount::text, currency, status, created_at
		FROM payment_attempts WHERE tenant_id=$1 AND invoice_id=$2 ORDER BY created_at DESC`,
		p.ActiveTenant.ID, invoiceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, provider, amount, refunded, currency, status string
		var createdAt time.Time
		if err := rows.Scan(&id, &provider, &amount, &refunded, &currency, &status, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "provider": provider, "amount": amount,
			"refunded_amount": refunded, "currency": currency, "status": status, "created_at": createdAt})
	}
	writeData(w, http.StatusOK, out, nil)
}
