package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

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
		a.fail(w, r, err)
		return
	}
	result, err := integrations.CreateRazorpayOrder(r.Context(), config, pricing.TotalAmount, pricing.Currency, pricing.ID,
		map[string]string{
			"checkout_id": pricing.ID,
			"plan_id":     pricing.PlanID,
			"tenant_id":   p.ActiveTenant.ID,
		})
	if err != nil {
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

	if _, err := a.pool.Exec(r.Context(), `
		UPDATE subscription_checkouts
		SET provider='razorpay', provider_checkout_id=$2, checkout_url=''
		WHERE tenant_id=$1 AND id=$3`, p.ActiveTenant.ID, result.ID, pricing.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO payment_attempts
			(tenant_id, subscription_checkout_id, provider, provider_order_id, amount, currency, status, raw, created_by)
		VALUES ($1,$2,'razorpay',$3,$4,$5,$6,$7,$8)`,
		p.ActiveTenant.ID, pricing.ID, result.ID, pricing.TotalAmount.StringFixed(4),
		pricing.Currency, result.Status, result.Raw, p.User.ID); err != nil {
		a.fail(w, r, err)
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

	var attemptID, attemptStatus string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT id, status FROM payment_attempts
		WHERE tenant_id=$1 AND subscription_checkout_id=$2 AND provider='razorpay'
		  AND provider_order_id=$3 ORDER BY created_at DESC LIMIT 1`,
		p.ActiveTenant.ID, req.CheckoutID, req.RazorpayOrderID).Scan(&attemptID, &attemptStatus); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusBadRequest, "ORDER_NOT_FOUND", "This Razorpay order does not belong to the current checkout.")
			return
		}
		a.fail(w, r, err)
		return
	}

	if _, err := a.pool.Exec(r.Context(), `
		UPDATE payment_attempts
		SET status='paid', raw=COALESCE(raw,'{}'::jsonb) || $3::jsonb, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, attemptID,
		map[string]any{
			"razorpay_order_id":   req.RazorpayOrderID,
			"razorpay_payment_id": req.RazorpayPaymentID,
			"verified_at":         "signature_verified",
		}); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.activateSubscriptionCheckout(r.Context(), p.ActiveTenant.ID, req.CheckoutID, req.RazorpayOrderID); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"status":      "paid",
		"activated":   true,
		"checkout_id": req.CheckoutID,
		"order_id":    req.RazorpayOrderID,
		"payment_id":  req.RazorpayPaymentID,
	}, nil)
}
