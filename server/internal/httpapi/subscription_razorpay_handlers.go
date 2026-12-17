package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/integrations"
)

// razorpayCheckoutConfig prefers the platform-configured Razorpay account and
// falls back to RAZORPAY_KEY_ID / RAZORPAY_KEY_SECRET for local and early
// deployments. The secret never leaves the backend.
func (a *API) razorpayCheckoutConfig(ctx context.Context) (map[string]any, error) {
	config, enabled, err := a.platformPaymentConfig(ctx, "razorpay")
	if err == nil && enabled && stringConfig(config, "key_id") != "" && stringConfig(config, "key_secret") != "" {
		return config, nil
	}
	if a.cfg.RazorpayKeyID != "" && a.cfg.RazorpayKeySecret != "" {
		return map[string]any{
			"key_id":     a.cfg.RazorpayKeyID,
			"key_secret": a.cfg.RazorpayKeySecret,
		}, nil
	}
	return nil, invalid("provider", "NOT_CONFIGURED", "Razorpay is not configured for plan payments.")
}

var createRazorpaySubscriptionOrder = integrations.CreateRazorpayOrder

func (a *API) handleCreateRazorpaySubscriptionOrder(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		PlanID     string `json:"plan_id"`
		CouponCode string `json:"coupon_code"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	pricing, err := a.createSubscriptionCheckout(r.Context(), p.ActiveTenant.ID, p.User.ID, req.PlanID, req.CouponCode)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if pricing.TotalAmount.IsZero() {
		if err := a.activateSubscriptionCheckout(r.Context(), p.ActiveTenant.ID, pricing.ID, ""); err != nil {
			_ = a.compensatePendingCheckout(r.Context(), p.ActiveTenant.ID, pricing.ID, "", "zero_value_activation_failed", checkoutStatusFailed, false, "", nil)
			a.fail(w, r, err)
			return
		}
		writeData(w, http.StatusCreated, map[string]any{
			"checkout_id": pricing.ID, "activated": true, "amount": "0.00", "currency": pricing.Currency,
		}, nil)
		return
	}

	config, err := a.razorpayCheckoutConfig(r.Context())
	if err != nil {
		if compErr := a.compensatePendingCheckout(r.Context(), p.ActiveTenant.ID, pricing.ID, "razorpay",
			"provider_not_configured", checkoutStatusCancelled, false, "", map[string]any{"provider_configured": false}); compErr != nil {
			a.fail(w, r, compErr)
			return
		}
		a.fail(w, r, err)
		return
	}
	result, err := createRazorpaySubscriptionOrder(r.Context(), config, pricing.TotalAmount, pricing.Currency, pricing.ID,
		map[string]string{
			"checkout_id": pricing.ID,
			"plan_id":     pricing.PlanID,
			"tenant_id":   p.ActiveTenant.ID,
		})
	if err != nil {
		timeout := isProviderTimeout(err)
		reason := "provider_order_creation_failed"
		if timeout {
			reason = "provider_order_creation_timeout"
		}
		if compErr := a.compensatePendingCheckout(r.Context(), p.ActiveTenant.ID, pricing.ID, "razorpay",
			reason, checkoutStatusFailed, true, "", map[string]any{
				"timeout": timeout, "provider_order_creation_outcome_unknown": true,
			}); compErr != nil {
			a.fail(w, r, compErr)
			return
		}
		switch {
		case errors.Is(err, integrations.ErrRazorpayUnauthorized):
			writeError(w, r, http.StatusUnauthorized, "RAZORPAY_AUTH_FAILED", "Razorpay authentication failed. Check the platform Razorpay credentials.")
		case errors.Is(err, integrations.ErrRazorpayAmount):
			writeError(w, r, http.StatusBadRequest, "AMOUNT_TOO_SMALL", "The plan amount must be at least 100 paise.")
		default:
			writeError(w, r, http.StatusInternalServerError, "RAZORPAY_ORDER_FAILED", "Could not create the Razorpay order.")
		}
		return
	}
	checkoutStateChanged := false
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := lockTenantSubscriptionLifecycle(r.Context(), tx, p.ActiveTenant.ID); err != nil {
			return err
		}
		var status, amountRaw, cur string
		if err := tx.QueryRow(r.Context(), `
			SELECT status, amount::text, currency FROM subscription_checkouts
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, p.ActiveTenant.ID, pricing.ID).
			Scan(&status, &amountRaw, &cur); err != nil {
			return err
		}
		if status != checkoutStatusPending {
			reconOrderID, reconKey := compensationReconciliationIdentity(pricing.ID, result.ID)
			_, _, recErr := a.recordPaymentReconciliationTx(r.Context(), tx, p.ActiveTenant.ID, pricing.ID, "",
				"provider_order_created_checkout_not_pending", "razorpay", reconOrderID, "",
				amountRaw, cur, map[string]any{"checkout_status": status, "provider": "razorpay", "provider_order_id": reconOrderID},
				reconKey)
			if recErr != nil {
				return recErr
			}
			// Commit the reconciliation record in this transaction before
			// returning the client error; rolling it back would lose the
			// remote provider order reference.
			checkoutStateChanged = true
			return nil
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE subscription_checkouts
			SET provider='razorpay', provider_checkout_id=$2, checkout_url='', updated_at=now()
			WHERE tenant_id=$1 AND id=$3`, p.ActiveTenant.ID, result.ID, pricing.ID); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `
			INSERT INTO payment_attempts
				(tenant_id, subscription_checkout_id, provider, provider_order_id, amount, currency, status, raw, created_by)
			VALUES ($1,$2,'razorpay',$3,$4,$5,$6,$7,$8)`,
			p.ActiveTenant.ID, pricing.ID, result.ID, pricing.TotalAmount.StringFixed(4),
			pricing.Currency, result.Status, result.Raw, p.User.ID)
		return err
	})
	if err != nil {
		if compErr := a.compensatePendingCheckout(r.Context(), p.ActiveTenant.ID, pricing.ID, "razorpay",
			"provider_order_persist_failed", checkoutStatusFailed, true, result.ID,
			map[string]any{"timeout": false, "provider_order_id": result.ID}); compErr != nil {
			a.fail(w, r, compErr)
			return
		}
		a.fail(w, r, err)
		return
	}
	if checkoutStateChanged {
		a.fail(w, r, invalid("checkout", "CHECKOUT_STATE_CHANGED", "This checkout can no longer be paid."))
		return
	}
	writeData(w, http.StatusCreated, map[string]any{
		"checkout_id": pricing.ID,
		"order_id":    result.ID,
		"amount":      result.Amount,
		"currency":    result.Currency,
		"key_id":      stringConfig(config, "key_id"),
		"name":        "Sewio",
		"description": "Sewio " + pricing.PlanName + " subscription",
		"plan_name":   pricing.PlanName,
	}, nil)
}

func (a *API) handleVerifyRazorpaySubscriptionPayment(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		CheckoutID        string `json:"checkout_id"`
		RazorpayOrderID   string `json:"razorpay_order_id"`
		RazorpayPaymentID string `json:"razorpay_payment_id"`
		RazorpaySignature string `json:"razorpay_signature"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.CheckoutID = strings.TrimSpace(req.CheckoutID)
	req.RazorpayOrderID = strings.TrimSpace(req.RazorpayOrderID)
	req.RazorpayPaymentID = strings.TrimSpace(req.RazorpayPaymentID)
	req.RazorpaySignature = strings.TrimSpace(req.RazorpaySignature)
	if req.CheckoutID == "" || req.RazorpayOrderID == "" || req.RazorpayPaymentID == "" || req.RazorpaySignature == "" {
		writeError(w, r, http.StatusBadRequest, "MISSING_FIELDS", "checkout_id, razorpay_order_id, razorpay_payment_id and razorpay_signature are required.")
		return
	}

	config, err := a.razorpayCheckoutConfig(r.Context())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "PROVIDER_NOT_CONFIGURED", "Razorpay is not configured.")
		return
	}
	if !integrations.VerifyRazorpaySignature(stringConfig(config, "key_secret"), req.RazorpayOrderID, req.RazorpayPaymentID, req.RazorpaySignature) {
		writeError(w, r, http.StatusBadRequest, "SIGNATURE_MISMATCH", "Payment signature verification failed.")
		return
	}

	var attemptID string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT id::text FROM payment_attempts
		WHERE tenant_id=$1 AND subscription_checkout_id=$2 AND provider='razorpay'
		  AND provider_order_id=$3 ORDER BY created_at DESC LIMIT 1`,
		p.ActiveTenant.ID, req.CheckoutID, req.RazorpayOrderID).Scan(&attemptID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusBadRequest, "ORDER_NOT_FOUND", "This Razorpay order does not belong to the current checkout.")
			return
		}
		a.fail(w, r, err)
		return
	}

	result, err := a.applySubscriptionPaymentEvent(r.Context(), subscriptionPaymentEvent{
		TenantID: p.ActiveTenant.ID, AttemptID: attemptID, CheckoutID: req.CheckoutID,
		Provider: "razorpay", ProviderOrderID: req.RazorpayOrderID, PaymentID: req.RazorpayPaymentID,
		EventType: "razorpay.standard_checkout.verify", Status: "signature_verified", Outcome: "paid",
		Raw: map[string]any{
			"razorpay_order_id":   req.RazorpayOrderID,
			"razorpay_payment_id": req.RazorpayPaymentID,
			"verified_at":         "signature_verified",
		},
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	status := "paid"
	if result.ReconciliationRequired {
		status = "reconciliation_required"
	}
	writeData(w, http.StatusOK, map[string]any{
		"status":                  status,
		"activated":               result.Activated,
		"reconciliation_required": result.ReconciliationRequired,
		"checkout_id":             req.CheckoutID,
		"order_id":                req.RazorpayOrderID,
		"payment_id":              req.RazorpayPaymentID,
	}, nil)
}
