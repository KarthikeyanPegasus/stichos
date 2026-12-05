package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

type subscriptionChargeAttempt struct {
	ID            string    `json:"id"`
	InvoiceID     string    `json:"invoice_id"`
	AttemptNumber int       `json:"attempt_number"`
	Provider      *string   `json:"provider,omitempty"`
	Status        string    `json:"status"`
	FailureReason *string   `json:"failure_reason,omitempty"`
	CheckoutURL   *string   `json:"checkout_url,omitempty"`
	Amount        string    `json:"amount"`
	Currency      string    `json:"currency"`
	CreatedAt     time.Time `json:"created_at"`
}

func (a *API) handleRetrySubscriptionInvoice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var status, invoiceNumber string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status, invoice_number FROM subscription_invoices
		WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&status, &invoiceNumber); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if status != "issued" {
		writeError(w, r, http.StatusConflict, "INVOICE_NOT_PAYABLE", "Only issued subscription invoices can be retried.")
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "subscription.charge.retry_requested", EntityType: "subscription_invoice",
		EntityID: &id, After: map[string]any{"invoice_number": invoiceNumber},
		CorrelationID: correlationID(r.Context()),
	})
	outcome, err := a.billing.Attempt(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, outcome, nil)
}

func (a *API) handleListSubscriptionChargeAttempts(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	invoiceID := strings.TrimSpace(r.URL.Query().Get("invoice_id"))
	if invoiceID != "" {
		if _, err := uuid.Parse(invoiceID); err != nil {
			a.fail(w, r, invalid("invoice_id", "INVALID_UUID", "Invoice id is invalid."))
			return
		}
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, invoice_id, attempt_number, provider, status, failure_reason, checkout_url,
		       amount::text, currency, created_at
		FROM subscription_charge_attempts
		WHERE tenant_id=$1 AND (NULLIF($2,'')::uuid IS NULL OR invoice_id = NULLIF($2,'')::uuid)
		ORDER BY created_at DESC LIMIT 100`, p.ActiveTenant.ID, invoiceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []subscriptionChargeAttempt{}
	for rows.Next() {
		var attempt subscriptionChargeAttempt
		if err := rows.Scan(&attempt.ID, &attempt.InvoiceID, &attempt.AttemptNumber, &attempt.Provider,
			&attempt.Status, &attempt.FailureReason, &attempt.CheckoutURL, &attempt.Amount,
			&attempt.Currency, &attempt.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, attempt)
	}
	writeData(w, http.StatusOK, out, nil)
}
