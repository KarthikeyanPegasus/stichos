package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/integrations"
)

// handleSubscriptionCheckout prices a plan (with an optional coupon), creates a
// hosted checkout and records the intent. A zero-value checkout activates
// immediately.
func (a *API) handleSubscriptionCheckout(w http.ResponseWriter, r *http.Request, p identity.Principal) {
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
	checkoutID := pricing.ID
	currency := pricing.Currency
	interval := pricing.Interval
	planName := pricing.PlanName
	amount := pricing.Amount
	taxAmount := pricing.TaxAmount
	totalAmount := pricing.TotalAmount
	discount := pricing.Discount

	if totalAmount.IsZero() {
		if err := a.activateSubscriptionCheckout(r.Context(), p.ActiveTenant.ID, checkoutID, ""); err != nil {
			a.fail(w, r, err)
			return
		}
		writeData(w, http.StatusCreated, map[string]any{
			"id": checkoutID, "activated": true, "amount": "0.00", "tax_amount": "0.00",
			"total_amount": "0.00", "currency": currency,
			"discount": discount.StringFixed(2), "plan_interval": interval,
		}, nil)
		return
	}

	provider := "razorpay"
	config, enabled, err := a.platformPaymentConfig(r.Context(), provider)
	if err != nil || !enabled {
		a.fail(w, r, invalid("provider", "NOT_CONFIGURED", "Razorpay is not configured for platform plan payments yet. Contact your platform administrator."))
		return
	}
	result, err := integrations.CreateCheckout(r.Context(), provider, config, integrations.CheckoutRequest{
		InvoiceID:   checkoutID,
		Description: "Sewio " + planName + " subscription",
		Amount:      totalAmount,
		Currency:    currency,
		SuccessURL:  a.cfg.FrontendURL + "/?billing=success",
		CancelURL:   a.cfg.FrontendURL + "/?billing=cancelled",
	})
	if err != nil {
		a.fail(w, r, invalid("provider", "CHECKOUT_FAILED", err.Error()))
		return
	}
	if _, err := a.pool.Exec(r.Context(), `
		UPDATE subscription_checkouts
		SET provider=$2, provider_checkout_id=$3, checkout_url=$4
		WHERE tenant_id=$1 AND id=$5`,
		p.ActiveTenant.ID, provider, result.ProviderOrderID, result.CheckoutURL, checkoutID); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO payment_attempts
			(tenant_id, subscription_checkout_id, provider, provider_order_id, amount, currency, status, checkout_url, raw, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		p.ActiveTenant.ID, checkoutID, provider, result.ProviderOrderID, totalAmount.StringFixed(4),
		currency, result.Status, result.CheckoutURL, result.Raw, p.User.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{
		"id": checkoutID, "activated": false, "checkout_url": result.CheckoutURL,
		"provider": provider, "amount": amount.StringFixed(2), "tax_amount": taxAmount.StringFixed(2),
		"total_amount": totalAmount.StringFixed(2), "currency": currency,
		"discount": discount.StringFixed(2), "plan_interval": interval,
	}, nil)
}

type subscriptionCheckoutPricing struct {
	ID                 string
	PlanID             string
	PlanName           string
	Currency           string
	Interval           string
	Price              decimal.Decimal
	Discount           decimal.Decimal
	Amount             decimal.Decimal
	TaxAmount          decimal.Decimal
	TotalAmount        decimal.Decimal
	PlaceOfSupply      string
	SupplyType         string
	CRMCouponID        *string
	CRMCouponCode      string
	TrialExtensionDays int
}

func (a *API) createSubscriptionCheckout(ctx context.Context, tenantID, userID, planID, couponCode string) (subscriptionCheckoutPricing, error) {
	planID = strings.TrimSpace(planID)
	couponCode = strings.ToUpper(strings.TrimSpace(couponCode))
	if planID == "" {
		return subscriptionCheckoutPricing{}, invalid("plan_id", "REQUIRED", "Choose a plan.")
	}
	var priceRaw, currency, interval, taxRateRaw, planName, planCode string
	if err := a.pool.QueryRow(ctx, `
		SELECT price::text, currency, billing_interval, tax_rate::text, name, code FROM plans
		WHERE id = $1 AND status = 'active'`, planID).Scan(&priceRaw, &currency, &interval, &taxRateRaw, &planName, &planCode); err != nil {
		return subscriptionCheckoutPricing{}, invalid("plan_id", "NOT_FOUND", "Plan was not found.")
	}
	price := decimal.RequireFromString(priceRaw)
	discount := decimal.Zero
	var couponID *string
	var crmCouponID *string
	crmCouponCode := ""
	trialExtensionDays := 0
	if couponCode != "" {
		// Validate CRM coupons first (all CRM discount types and eligibility
		// rules), falling back to legacy plan_coupons when the code is not in
		// the CRM coupon tables.
		var customerEmail string
		_ = a.pool.QueryRow(ctx, `SELECT email::text FROM users WHERE id=$1`, userID).Scan(&customerEmail)
		var existingCouponID string
		_ = a.pool.QueryRow(ctx, `SELECT id::text FROM crm_coupons WHERE upper(code)=upper($1)`, couponCode).Scan(&existingCouponID)
		excludeID := ""
		if existingCouponID != "" {
			_ = a.pool.QueryRow(ctx, `
				SELECT id::text FROM crm_coupon_redemptions
				WHERE coupon_id=$1 AND tenant_id=$2 AND redemption_status='applied'
				  AND subscription_checkout_id IS NULL
				ORDER BY created_at DESC LIMIT 1`, existingCouponID, tenantID).Scan(&excludeID)
		}
		priceForCheck := price
		validation, found, err := a.checkCRMCoupon(ctx, a.pool, crmCouponCheckInput{
			Code: couponCode, PlanCode: planCode, BillingFrequency: interval,
			Email: customerEmail, TenantID: tenantID,
			ExcludeRedemptionID: excludeID, Price: &priceForCheck, Now: time.Now(),
		})
		if err != nil {
			return subscriptionCheckoutPricing{}, err
		}
		if found {
			if validation == nil || !validation.Valid {
				reason := "INVALID"
				if validation != nil {
					reason = validation.Reason
				}
				return subscriptionCheckoutPricing{}, invalid("coupon_code", reason, "This coupon cannot be applied ("+reason+").")
			}
			crmCouponID = &validation.CouponID
			crmCouponCode = validation.CouponCode
			discount = validation.Discount
			trialExtensionDays = validation.TrialExtensionDays
		} else {
			var id, couponPlanID, discountType, discountValue string
			var maxRedemptions *int
			var redeemed int
			err := a.pool.QueryRow(ctx, `
				SELECT id, COALESCE(plan_id::text,''), discount_type, discount_value::text,
				       max_redemptions, redeemed_count
				FROM plan_coupons
				WHERE upper(code) = $1 AND status = 'active'
				  AND (starts_at IS NULL OR starts_at <= now())
				  AND (ends_at IS NULL OR ends_at >= now())
				  AND (max_redemptions IS NULL OR redeemed_count < max_redemptions)`,
				couponCode).Scan(&id, &couponPlanID, &discountType, &discountValue, &maxRedemptions, &redeemed)
			if err != nil {
				return subscriptionCheckoutPricing{}, invalid("coupon_code", "INVALID", "This coupon is not active or has expired.")
			}
			if couponPlanID != "" && couponPlanID != planID {
				return subscriptionCheckoutPricing{}, invalid("coupon_code", "PLAN_MISMATCH", "This coupon does not apply to the selected plan.")
			}
			couponID = &id
			value := decimal.RequireFromString(discountValue)
			if discountType == "percent" {
				discount = price.Mul(value).Div(decimal.NewFromInt(100))
			} else {
				discount = value
			}
			if discount.GreaterThan(price) {
				discount = price
			}
		}
	}
	amount := price.Sub(discount).Round(2)
	if amount.IsNegative() {
		amount = decimal.Zero
	}
	taxRate := decimal.RequireFromString(taxRateRaw)
	taxAmount := amount.Mul(taxRate).Div(decimal.NewFromInt(100)).Round(2)
	totalAmount := amount.Add(taxAmount)
	placeOfSupply := a.tenantGSTState(ctx, tenantID)
	supplyType := "intra"
	supplierState := strings.ToUpper(strings.TrimSpace(a.cfg.PlatformGSTStateCode))
	if supplierState != "" && placeOfSupply != "" && placeOfSupply != supplierState {
		supplyType = "inter"
	}

	pricing := subscriptionCheckoutPricing{
		PlanID: planID, PlanName: planName, Currency: currency, Interval: interval,
		Price: price, Discount: discount, Amount: amount, TaxAmount: taxAmount,
		TotalAmount: totalAmount, PlaceOfSupply: placeOfSupply, SupplyType: supplyType,
		CRMCouponID: crmCouponID, CRMCouponCode: crmCouponCode, TrialExtensionDays: trialExtensionDays,
	}
	tx, err := a.pool.Begin(ctx)
	if err != nil {
		return subscriptionCheckoutPricing{}, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := tx.QueryRow(ctx, `
		INSERT INTO subscription_checkouts
			(tenant_id, plan_id, coupon_id, coupon_code, gross_amount, discount_amount, amount,
			 tax_amount, total_amount, currency, place_of_supply, supply_type, created_by,
			 crm_coupon_id, crm_coupon_code, trial_extension_days)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,''),$12,$13,$14,NULLIF($15,''),$16) RETURNING id`,
		tenantID, planID, couponID, nullIfEmpty(couponCode), price.StringFixed(4),
		discount.StringFixed(4), amount.StringFixed(4), taxAmount.StringFixed(4),
		totalAmount.StringFixed(4), currency, placeOfSupply, supplyType, userID,
		crmCouponID, crmCouponCode, trialExtensionDays).Scan(&pricing.ID); err != nil {
		return subscriptionCheckoutPricing{}, err
	}
	if crmCouponID != nil {
		var customerEmail string
		_ = tx.QueryRow(ctx, `SELECT email::text FROM users WHERE id=$1`, userID).Scan(&customerEmail)
		var subscriptionID string
		_ = tx.QueryRow(ctx, `SELECT id::text FROM subscriptions WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 1`, tenantID).Scan(&subscriptionID)
		priceCopy := price
		if _, _, _, err := a.applyCRMCouponTx(ctx, tx, crmCouponApplyInput{
			Code: crmCouponCode, TenantID: tenantID, UserID: userID, Email: customerEmail,
			PlanCode: planCode, BillingFrequency: interval, SubscriptionID: subscriptionID,
			CheckoutID: pricing.ID, Price: &priceCopy, ApplyTrialExtension: false,
			Now: time.Now(), Source: "checkout",
		}); err != nil {
			return subscriptionCheckoutPricing{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return subscriptionCheckoutPricing{}, err
	}
	return pricing, nil
}

func (a *API) tenantGSTState(ctx context.Context, tenantID string) string {
	var state, gstin string
	_ = a.pool.QueryRow(ctx, `
		SELECT COALESCE(address_json->>'state_code', address_json->>'state', ''), COALESCE(gstin,'')
		FROM tenant_business_profiles WHERE tenant_id=$1`, tenantID).Scan(&state, &gstin)
	state = strings.ToUpper(strings.TrimSpace(state))
	if len(state) >= 2 {
		return state[:2]
	}
	gstin = strings.TrimSpace(gstin)
	if len(gstin) >= 2 {
		return strings.ToUpper(gstin[:2])
	}
	return ""
}

// activateSubscriptionCheckout applies a paid checkout to the latest subscription.
func (a *API) activateSubscriptionCheckout(ctx context.Context, tenantID, checkoutID, providerOrderID string) error {
	return database.WithTx(ctx, a.pool, func(tx pgx.Tx) error {
		var planID, currency, interval, status, planName, amount, taxAmount, totalAmount, supplyType string
		var taxRate, placeOfSupply *string
		var couponID, crmCouponID, crmCouponCode *string
		var trialExtensionDays int
		err := tx.QueryRow(ctx, `
			SELECT sc.plan_id, sc.currency, sc.status, sc.coupon_id, p.billing_interval, p.name,
			       sc.amount::text, sc.tax_amount::text, sc.total_amount::text,
			       p.tax_rate::text, sc.place_of_supply, sc.supply_type,
			       sc.crm_coupon_id::text, sc.crm_coupon_code, sc.trial_extension_days
			FROM subscription_checkouts sc
			JOIN plans p ON p.id = sc.plan_id
			WHERE sc.tenant_id = $1 AND sc.id = $2 FOR UPDATE`, tenantID, checkoutID).
			Scan(&planID, &currency, &status, &couponID, &interval, &planName, &amount, &taxAmount,
				&totalAmount, &taxRate, &placeOfSupply, &supplyType,
				&crmCouponID, &crmCouponCode, &trialExtensionDays)
		if err != nil {
			return err
		}
		if status != "pending" {
			return nil
		}
		periodEndSQL := "now() + interval '30 days'"
		if interval == "yearly" {
			periodEndSQL = "now() + interval '1 year'"
		}
		var subscriptionID string
		if err := tx.QueryRow(ctx, `
			SELECT id FROM subscriptions WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 1 FOR UPDATE`,
			tenantID).Scan(&subscriptionID); err != nil {
			return err
		}
		var periodStart, periodEnd time.Time
		if err := tx.QueryRow(ctx, `
			UPDATE subscriptions
			SET plan_id=$3, status='active', trial_end=NULL, period_start=now(),
			    period_end=`+periodEndSQL+`, cancel_at_period_end=false,
			    dunning_attempts=0, last_dunning_at=NULL,
			    provider=$4, provider_subscription_id=$5, updated_at=now()
			WHERE tenant_id=$1 AND id=$2
			RETURNING period_start, period_end`,
			tenantID, subscriptionID, planID, "checkout", nullIfEmpty(providerOrderID)).
			Scan(&periodStart, &periodEnd); err != nil {
			return err
		}
		if trialExtensionDays > 0 {
			if err := tx.QueryRow(ctx, `
				UPDATE subscriptions SET period_end = period_end + ($3 || ' days')::interval, updated_at=now()
				WHERE tenant_id=$1 AND id=$2 RETURNING period_end`,
				tenantID, subscriptionID, trialExtensionDays).Scan(&periodEnd); err != nil {
				return err
			}
		}
		cgst, sgst, igst := decimal.Zero, decimal.Zero, decimal.Zero
		taxTotal := decimal.RequireFromString(taxAmount)
		if supplyType == "inter" {
			igst = taxTotal
		} else {
			cgst = taxTotal.Div(decimal.NewFromInt(2))
			sgst = taxTotal.Sub(cgst)
		}
		rate := "0"
		if taxRate != nil {
			rate = *taxRate
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO subscription_invoices
				(tenant_id, subscription_id, checkout_id, invoice_number, period_start, period_end,
				 description, subtotal, tax_total, total, currency, status, paid_at,
				 tax_rate, cgst_total, sgst_total, igst_total, place_of_supply, supply_type)
			VALUES ($1,$2,$3,'SAS-'||lpad(nextval('subscription_invoice_seq')::text,6,'0'),
			        $4,$5,$6,$7,$8,$9,$10,'paid',now(),
			        $11,$12,$13,$14,$15,$16)`,
			tenantID, subscriptionID, checkoutID, periodStart, periodEnd,
			"Sewio "+planName+" subscription", amount, taxAmount, totalAmount, currency,
			rate, cgst.StringFixed(4), sgst.StringFixed(4), igst.StringFixed(4),
			placeOfSupply, supplyType); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE subscription_checkouts SET status='paid', completed_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, checkoutID); err != nil {
			return err
		}
		if couponID != nil {
			if _, err := tx.Exec(ctx, `
				UPDATE plan_coupons SET redeemed_count = redeemed_count + 1, updated_at = now()
				WHERE id = $1`, *couponID); err != nil {
				return err
			}
		}
		now := time.Now()
		amountDecimal := decimal.RequireFromString(amount)
		if crmCouponID != nil {
			var redemptionID string
			err := tx.QueryRow(ctx, `
				SELECT id::text FROM crm_coupon_redemptions
				WHERE subscription_checkout_id=$1 AND coupon_id=$2
				ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, checkoutID, *crmCouponID).Scan(&redemptionID)
			if errors.Is(err, pgx.ErrNoRows) {
				err = tx.QueryRow(ctx, `
					SELECT id::text FROM crm_coupon_redemptions
					WHERE coupon_id=$1 AND tenant_id=$2 AND redemption_status='applied'
					ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, *crmCouponID, tenantID).Scan(&redemptionID)
			}
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if redemptionID != "" {
				if err := a.markCRMCouponPaymentTx(ctx, tx, redemptionID, subscriptionID, checkoutID, amountDecimal, now); err != nil {
					return err
				}
			}
		}
		couponCodeForAttribution := ""
		if crmCouponCode != nil {
			couponCodeForAttribution = *crmCouponCode
		}
		if crmCouponID == nil {
			if err := a.recordAttributedTenantPaymentTx(ctx, tx, tenantID, subscriptionID, amountDecimal, couponCodeForAttribution, now); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO subscription_events (tenant_id, subscription_id, event_type, payload)
			VALUES ($1,$2,'checkout_paid',$3)`, tenantID, subscriptionID,
			map[string]any{"checkout_id": checkoutID, "plan_id": planID}); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'tenant.subscription_changed','tenant',$1,$2)`,
			tenantID, map[string]any{"checkout_id": checkoutID, "plan_id": planID})
		return err
	})
}
