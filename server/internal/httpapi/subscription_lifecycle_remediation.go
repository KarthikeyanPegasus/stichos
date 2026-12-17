package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
)

const (
	checkoutStatusPending                = "pending"
	checkoutStatusPaid                   = "paid"
	checkoutStatusCancelled              = "cancelled"
	checkoutStatusExpired                = "expired"
	checkoutStatusFailed                 = "failed"
	checkoutStatusSuperseded             = "superseded"
	checkoutStatusReconciliationRequired = "reconciliation_required"
)

type subscriptionActivationResult struct {
	Activated              bool
	Duplicate              bool
	ReconciliationRequired bool
	CheckoutStatus         string
	ReconciliationID       string
	InvoiceID              string
	Reason                 string
}

type subscriptionPaymentResult = subscriptionActivationResult

type subscriptionPaymentEvent struct {
	TenantID        string
	AttemptID       string
	CheckoutID      string
	Provider        string
	ProviderOrderID string
	PaymentID       string
	EventType       string
	Status          string
	Outcome         string
	Raw             map[string]any
}

func lockTenantSubscriptionLifecycle(ctx context.Context, tx pgx.Tx, tenantID string) error {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('subscription-lifecycle'), hashtext($1))`, tenantID)
	return err
}

func isProviderTimeout(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func jsonMapString(value map[string]any) string {
	if value == nil {
		value = map[string]any{}
	}
	raw, _ := json.Marshal(value)
	return string(raw)
}

// compensationReconciliationIdentity returns the stable identity for a
// provider-order compensation reconciliation: one record per checkout/order
// pair. A missing provider order still has a single checkout-scoped identity,
// independent of the compensation reason or checkout state at retry time.
func compensationReconciliationIdentity(checkoutID, providerOrderID string) (orderID, idempotencyKey string) {
	orderID = strings.TrimSpace(providerOrderID)
	if orderID == "" {
		return "", "checkout:" + checkoutID + ":unbound_order"
	}
	return orderID, "checkout:" + checkoutID + ":unbound_order:" + orderID
}

// releaseCheckoutCouponReservationTx releases the reserved quota for a pending
// coupon application attached to a checkout. It is idempotent: only an
// 'applied' redemption is transitioned and decremented. Completed payments are
// never modified or deleted here.
func (a *API) releaseCheckoutCouponReservationTx(ctx context.Context, tx pgx.Tx, checkoutID, redemptionStatus, paymentStatus, reason string, extra map[string]any) (bool, error) {
	if strings.TrimSpace(checkoutID) == "" {
		return false, nil
	}
	var redemptionID, couponID, currentStatus string
	err := tx.QueryRow(ctx, `
		SELECT id::text, coupon_id::text, redemption_status
		FROM crm_coupon_redemptions
		WHERE subscription_checkout_id=$1
		ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, checkoutID).
		Scan(&redemptionID, &couponID, &currentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if currentStatus != "applied" {
		return false, nil
	}
	meta := map[string]any{
		"release_reason": reason,
		"released_by":    "payment_lifecycle",
		"released_at":    time.Now().UTC().Format(time.RFC3339),
	}
	for k, v := range extra {
		meta[k] = v
	}
	if _, err := tx.Exec(ctx, `
		UPDATE crm_coupon_redemptions
		SET redemption_status=$2, payment_status=$3,
		    metadata=metadata || $4::jsonb, updated_at=now()
		WHERE id=$1`, redemptionID, redemptionStatus, paymentStatus, jsonMapString(meta)); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE crm_coupons
		SET redemption_count=GREATEST(redemption_count-1,0), updated_at=now()
		WHERE id=$1`, couponID); err != nil {
		return false, err
	}
	return true, nil
}

// lockCouponReservationForCheckoutTx locks and verifies the redemption owned by
// this checkout. A coupon redemption must be bound to this checkout and still be
// applied/pending before activation may consume it.
func (a *API) lockCouponReservationForCheckoutTx(ctx context.Context, tx pgx.Tx, checkoutID, couponID string) (string, bool, error) {
	if strings.TrimSpace(couponID) == "" {
		return "", true, nil
	}
	var id, boundCouponID, status, paymentStatus string
	err := tx.QueryRow(ctx, `
		SELECT id::text, coupon_id::text, redemption_status, payment_status
		FROM crm_coupon_redemptions
		WHERE subscription_checkout_id=$1
		ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, checkoutID).
		Scan(&id, &boundCouponID, &status, &paymentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if boundCouponID != couponID || status != "applied" || paymentStatus != "pending" {
		return id, false, nil
	}
	return id, true, nil
}

func (a *API) recordPaymentReconciliationTx(ctx context.Context, tx pgx.Tx, tenantID, checkoutID, attemptID, reason, provider, orderID, paymentID, amountRaw, currency string, details map[string]any, idempotencyKey string) (string, bool, error) {
	if strings.TrimSpace(amountRaw) == "" {
		amountRaw = "0"
	}
	if strings.TrimSpace(currency) == "" {
		currency = "INR"
	}
	if details == nil {
		details = map[string]any{}
	}
	var reconID string
	err := tx.QueryRow(ctx, `
		INSERT INTO payment_reconciliations
			(tenant_id, subscription_checkout_id, payment_attempt_id, reason, provider,
			 provider_order_id, provider_payment_id, amount, currency, idempotency_key, details)
		VALUES ($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,$4,NULLIF($5,''),NULLIF($6,''),NULLIF($7,''),
		        $8,$9,$10,$11::jsonb)
		ON CONFLICT (idempotency_key) DO NOTHING
		RETURNING id::text`,
		tenantID, checkoutID, attemptID, reason, provider, orderID, paymentID,
		amountRaw, currency, idempotencyKey, jsonMapString(details)).Scan(&reconID)
	created := true
	if errors.Is(err, pgx.ErrNoRows) {
		created = false
		if err := tx.QueryRow(ctx, `SELECT id::text FROM payment_reconciliations WHERE idempotency_key=$1`, idempotencyKey).Scan(&reconID); err != nil {
			return "", false, err
		}
	} else if err != nil {
		return "", false, err
	}
	if created {
		tenant := tenantID
		entityID := reconID
		if err := audit.Record(ctx, tx, audit.Entry{
			TenantID: &tenant, Action: "payment.reconciliation_recorded",
			EntityType: "payment_reconciliation", EntityID: &entityID,
			After: map[string]any{
				"reason": reason, "checkout_id": checkoutID, "payment_attempt_id": attemptID,
				"provider": provider, "provider_order_id": orderID, "amount": amountRaw, "currency": currency,
			},
			Reason: reason, CorrelationID: correlationID(ctx),
		}); err != nil {
			return "", false, err
		}
	}
	return reconID, created, nil
}

// recordCompensationReconciliationTx records a provider-order compensation
// reconciliation with a stable checkout/order identity. It also reuses legacy
// pre-fix empty-order rows keyed by checkout/reason so an upgrade cannot create
// a second open reconciliation for the same checkout with unknown order ID.
func (a *API) recordCompensationReconciliationTx(ctx context.Context, tx pgx.Tx, tenantID, checkoutID, provider, orderID, reason, idempotencyKey, amountRaw, currency string, details map[string]any) (string, bool, error) {
	if strings.TrimSpace(orderID) == "" {
		var existingID string
		err := tx.QueryRow(ctx, `
			SELECT id::text FROM payment_reconciliations
			WHERE subscription_checkout_id=$1 AND provider_order_id IS NULL
			  AND idempotency_key LIKE $2
			ORDER BY created_at, id LIMIT 1 FOR UPDATE`,
			checkoutID, "checkout:"+checkoutID+":provider_unresolved:%").Scan(&existingID)
		if err == nil {
			return existingID, false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", false, err
		}
	}
	return a.recordPaymentReconciliationTx(ctx, tx, tenantID, checkoutID, "", reason, provider, orderID, "", amountRaw, currency, details, idempotencyKey)
}

// supersedeOtherPendingCheckoutsTx closes any other pending checkout for the
// same tenant after one checkout activates. Their provider orders may still be
// payable; late payments will be recorded for reconciliation instead of
// creating another invoice or subscription activation.
func (a *API) supersedeOtherPendingCheckoutsTx(ctx context.Context, tx pgx.Tx, tenantID, paidCheckoutID, reason string) error {
	rows, err := tx.Query(ctx, `
		SELECT id::text, amount::text, currency
		FROM subscription_checkouts
		WHERE tenant_id=$1 AND id<>$2 AND status='pending'
		ORDER BY created_at, id
		FOR UPDATE`, tenantID, paidCheckoutID)
	if err != nil {
		return err
	}
	type pendingCheckout struct {
		id, amount, currency string
	}
	var others []pendingCheckout
	for rows.Next() {
		var item pendingCheckout
		if err := rows.Scan(&item.id, &item.amount, &item.currency); err != nil {
			rows.Close()
			return err
		}
		others = append(others, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, other := range others {
		attemptRows, err := tx.Query(ctx, `
			SELECT id::text, COALESCE(provider,''), COALESCE(provider_order_id,'')
			FROM payment_attempts
			WHERE subscription_checkout_id=$1 AND status='paid'
			ORDER BY created_at FOR UPDATE`, other.id)
		if err != nil {
			return err
		}
		type paidAttempt struct{ id, provider, orderID string }
		var paidAttempts []paidAttempt
		for attemptRows.Next() {
			var pa paidAttempt
			if err := attemptRows.Scan(&pa.id, &pa.provider, &pa.orderID); err != nil {
				attemptRows.Close()
				return err
			}
			paidAttempts = append(paidAttempts, pa)
		}
		attemptRows.Close()
		if err := attemptRows.Err(); err != nil {
			return err
		}
		if len(paidAttempts) > 0 {
			if _, err := tx.Exec(ctx, `
				UPDATE subscription_checkouts
				SET status='reconciliation_required', status_reason=$2, updated_at=now()
				WHERE id=$1`, other.id, "superseded_checkout_already_paid"); err != nil {
				return err
			}
			for _, pa := range paidAttempts {
				if _, err := tx.Exec(ctx, `
					UPDATE payment_attempts SET status='reconciliation_required', updated_at=now() WHERE id=$1`, pa.id); err != nil {
					return err
				}
				_, _, err := a.recordPaymentReconciliationTx(ctx, tx, tenantID, other.id, pa.id,
					"superseded_checkout_already_paid", pa.provider, pa.orderID, "", other.amount, other.currency,
					map[string]any{"superseded_by_checkout_id": paidCheckoutID, "reason": reason},
					"checkout:"+other.id+":attempt:"+pa.id)
				if err != nil {
					return err
				}
			}
		} else {
			if _, err := tx.Exec(ctx, `
				UPDATE subscription_checkouts
				SET status='superseded', status_reason=$2, updated_at=now()
				WHERE id=$1`, other.id, reason); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE payment_attempts
				SET status='cancelled', raw=raw || $2::jsonb, updated_at=now()
				WHERE subscription_checkout_id=$1 AND status IN ('created','pending')`,
				other.id, jsonMapString(map[string]any{"cancelled_reason": reason, "superseded_by_checkout_id": paidCheckoutID})); err != nil {
				return err
			}
		}
		if _, err := a.releaseCheckoutCouponReservationTx(ctx, tx, other.id, "cancelled", "not_applicable",
			"checkout_superseded", map[string]any{"superseded_by_checkout_id": paidCheckoutID}); err != nil {
			return err
		}
		tenant := tenantID
		entityID := other.id
		action := "payment.checkout_superseded"
		if len(paidAttempts) > 0 {
			action = "payment.checkout_superseded_reconciliation"
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			TenantID: &tenant, Action: action, EntityType: "subscription_checkout", EntityID: &entityID,
			After:  map[string]any{"status": map[bool]string{true: checkoutStatusReconciliationRequired, false: checkoutStatusSuperseded}[len(paidAttempts) > 0], "superseded_by_checkout_id": paidCheckoutID, "reason": reason},
			Reason: reason, CorrelationID: correlationID(ctx),
		}); err != nil {
			return err
		}
	}
	return nil
}

// activatePendingSubscriptionCheckoutTx performs the one-and-only activation
// for a pending checkout inside an existing tenant-serialized transaction.
func (a *API) activatePendingSubscriptionCheckoutTx(ctx context.Context, tx pgx.Tx, tenantID, checkoutID, providerOrderID string) (subscriptionActivationResult, error) {
	var result subscriptionActivationResult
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
		if errors.Is(err, pgx.ErrNoRows) {
			return result, errNotFound
		}
		return result, err
	}
	result.CheckoutStatus = status
	if status == checkoutStatusPaid {
		result.Duplicate = true
		return result, nil
	}
	if status != checkoutStatusPending {
		return result, nil
	}
	var redemptionID string
	if crmCouponID != nil {
		var valid bool
		redemptionID, valid, err = a.lockCouponReservationForCheckoutTx(ctx, tx, checkoutID, *crmCouponID)
		if err != nil {
			return result, err
		}
		if !valid {
			return result, invalid("coupon_code", "COUPON_RESERVATION_INVALID", "The coupon reservation is no longer valid for activation.")
		}
	}
	periodEndSQL := "now() + interval '30 days'"
	if interval == "yearly" {
		periodEndSQL = "now() + interval '1 year'"
	}
	var subscriptionID string
	if err := tx.QueryRow(ctx, `
		SELECT id FROM subscriptions WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 1 FOR UPDATE`,
		tenantID).Scan(&subscriptionID); err != nil {
		return result, err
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
		return result, err
	}
	if trialExtensionDays > 0 {
		if err := tx.QueryRow(ctx, `
			UPDATE subscriptions SET period_end = period_end + ($3 || ' days')::interval, updated_at=now()
			WHERE tenant_id=$1 AND id=$2 RETURNING period_end`,
			tenantID, subscriptionID, trialExtensionDays).Scan(&periodEnd); err != nil {
			return result, err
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
	var invoiceID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO subscription_invoices
			(tenant_id, subscription_id, checkout_id, invoice_number, period_start, period_end,
			 description, subtotal, tax_total, total, currency, status, paid_at,
			 tax_rate, cgst_total, sgst_total, igst_total, place_of_supply, supply_type)
		VALUES ($1,$2,$3,'SAS-'||lpad(nextval('subscription_invoice_seq')::text,6,'0'),
		        $4,$5,$6,$7,$8,$9,$10,'paid',now(),
		        $11,$12,$13,$14,$15,$16)
		RETURNING id::text`,
		tenantID, subscriptionID, checkoutID, periodStart, periodEnd,
		"Sewio "+planName+" subscription", amount, taxAmount, totalAmount, currency,
		rate, cgst.StringFixed(4), sgst.StringFixed(4), igst.StringFixed(4),
		placeOfSupply, supplyType).Scan(&invoiceID); err != nil {
		return result, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE subscription_checkouts
		SET status='paid', completed_at=now(), status_reason=NULL, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, tenantID, checkoutID); err != nil {
		return result, err
	}
	if couponID != nil {
		if _, err := tx.Exec(ctx, `
			UPDATE plan_coupons SET redeemed_count = redeemed_count + 1, updated_at = now()
			WHERE id = $1`, *couponID); err != nil {
			return result, err
		}
	}
	now := time.Now()
	amountDecimal := decimal.RequireFromString(amount)
	if crmCouponID != nil {
		if redemptionID == "" {
			return result, invalid("coupon_code", "COUPON_RESERVATION_INVALID", "The coupon reservation is no longer valid for activation.")
		}
		if err := a.markCRMCouponPaymentTx(ctx, tx, redemptionID, subscriptionID, checkoutID, amountDecimal, now); err != nil {
			return result, err
		}
	}
	couponCodeForAttribution := ""
	if crmCouponCode != nil {
		couponCodeForAttribution = *crmCouponCode
	}
	if crmCouponID == nil {
		if err := a.recordAttributedTenantPaymentTx(ctx, tx, tenantID, subscriptionID, amountDecimal, couponCodeForAttribution, now); err != nil {
			return result, err
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO subscription_events (tenant_id, subscription_id, event_type, payload)
		VALUES ($1,$2,'checkout_paid',$3)`, tenantID, subscriptionID,
		map[string]any{"checkout_id": checkoutID, "plan_id": planID}); err != nil {
		return result, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
		VALUES ($1,'tenant.subscription_changed','tenant',$1,$2)`,
		tenantID, map[string]any{"checkout_id": checkoutID, "plan_id": planID}); err != nil {
		return result, err
	}
	if err := a.supersedeOtherPendingCheckoutsTx(ctx, tx, tenantID, checkoutID, "newer_checkout_paid"); err != nil {
		return result, err
	}
	tenant := tenantID
	entityID := checkoutID
	if err := audit.Record(ctx, tx, audit.Entry{
		TenantID: &tenant, Action: "payment.subscription_activated",
		EntityType: "subscription_checkout", EntityID: &entityID,
		After: map[string]any{
			"checkout_id": checkoutID, "invoice_id": invoiceID, "subscription_id": subscriptionID,
			"plan_id": planID, "provider_order_id": providerOrderID,
		},
		Reason: "checkout_paid", CorrelationID: correlationID(ctx),
	}); err != nil {
		return result, err
	}
	result.Activated = true
	result.CheckoutStatus = checkoutStatusPaid
	result.InvoiceID = invoiceID
	return result, nil
}

func (a *API) markPendingCheckoutReconciliationTx(ctx context.Context, tx pgx.Tx, ev subscriptionPaymentEvent, checkoutStatusBefore, reason string, releaseReservation, preserveCheckoutStatus bool) (subscriptionPaymentResult, error) {
	var result subscriptionPaymentResult
	var attemptStatus string
	if err := tx.QueryRow(ctx, `SELECT status FROM payment_attempts WHERE id=$1 FOR UPDATE`, ev.AttemptID).Scan(&attemptStatus); err != nil {
		return result, err
	}
	rawJSON := jsonMapString(ev.Raw)
	if _, err := tx.Exec(ctx, `
		UPDATE payment_attempts SET status='reconciliation_required', raw=raw || $2::jsonb, updated_at=now()
		WHERE id=$1`, ev.AttemptID, rawJSON); err != nil {
		return result, err
	}
	if !preserveCheckoutStatus {
		if _, err := tx.Exec(ctx, `
			UPDATE subscription_checkouts
			SET status='reconciliation_required', status_reason=$2, updated_at=now()
			WHERE id=$1`, ev.CheckoutID, reason); err != nil {
			return result, err
		}
	}
	var amountRaw, currency string
	if err := tx.QueryRow(ctx, `SELECT amount::text, currency FROM subscription_checkouts WHERE id=$1`, ev.CheckoutID).Scan(&amountRaw, &currency); err != nil {
		return result, err
	}
	if releaseReservation {
		if _, err := a.releaseCheckoutCouponReservationTx(ctx, tx, ev.CheckoutID, "cancelled", "not_applicable",
			reason, map[string]any{"obsolete_payment_reconciliation": true}); err != nil {
			return result, err
		}
	}
	reconID, _, err := a.recordPaymentReconciliationTx(ctx, tx, ev.TenantID, ev.CheckoutID, ev.AttemptID,
		reason, ev.Provider, ev.ProviderOrderID, ev.PaymentID, amountRaw, currency,
		map[string]any{
			"previous_checkout_status": checkoutStatusBefore,
			"provider_event":           ev.EventType,
			"provider_status":          ev.Status,
			"provider_payment_id":      ev.PaymentID,
			"voided_invoice":           false,
		},
		"checkout:"+ev.CheckoutID+":attempt:"+ev.AttemptID)
	if err != nil {
		return result, err
	}
	tenant := ev.TenantID
	entityID := ev.CheckoutID
	resultingStatus := checkoutStatusReconciliationRequired
	if preserveCheckoutStatus {
		resultingStatus = checkoutStatusBefore
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		TenantID: &tenant, Action: "payment.checkout_reconciliation_required",
		EntityType: "subscription_checkout", EntityID: &entityID,
		After: map[string]any{
			"status": resultingStatus, "previous_status": checkoutStatusBefore,
			"reconciliation_id": reconID, "attempt_id": ev.AttemptID, "reason": reason,
		},
		Reason: reason, CorrelationID: correlationID(ctx),
	}); err != nil {
		return result, err
	}
	result.ReconciliationRequired = true
	result.CheckoutStatus = resultingStatus
	result.ReconciliationID = reconID
	result.Reason = reason
	return result, nil
}

// applySubscriptionPaymentEvent atomically processes a verified provider
// payment event for a subscription checkout. All lifecycle transitions for a
// tenant are serialized through a transaction-scoped advisory lock and row
// locks. A paid obsolete/expired/superseded checkout is never activated; the
// payment is recorded for reconciliation instead.
func (a *API) applySubscriptionPaymentEvent(ctx context.Context, ev subscriptionPaymentEvent) (subscriptionPaymentResult, error) {
	var result subscriptionPaymentResult
	err := database.WithTx(ctx, a.pool, func(tx pgx.Tx) error {
		if err := lockTenantSubscriptionLifecycle(ctx, tx, ev.TenantID); err != nil {
			return err
		}
		var attemptCheckoutID *string
		var attemptStatus string
		err := tx.QueryRow(ctx, `
			SELECT subscription_checkout_id::text, status
			FROM payment_attempts
			WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, ev.AttemptID, ev.TenantID).
			Scan(&attemptCheckoutID, &attemptStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if attemptCheckoutID == nil || strings.TrimSpace(*attemptCheckoutID) != ev.CheckoutID {
			return invalid("checkout", "CHECKOUT_MISMATCH", "Payment attempt does not belong to this checkout.")
		}
		var checkoutTenant, checkoutStatus string
		var crmCouponID *string
		err = tx.QueryRow(ctx, `
			SELECT tenant_id::text, status, crm_coupon_id::text
			FROM subscription_checkouts
			WHERE id=$1 FOR UPDATE`, ev.CheckoutID).
			Scan(&checkoutTenant, &checkoutStatus, &crmCouponID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if checkoutTenant != ev.TenantID {
			return errNotFound
		}
		rawJSON := jsonMapString(ev.Raw)
		updateAttempt := func(status string) error {
			_, execErr := tx.Exec(ctx, `
				UPDATE payment_attempts SET status=$2, raw=raw || $3::jsonb, updated_at=now()
				WHERE id=$1`, ev.AttemptID, status, rawJSON)
			return execErr
		}
		mergeAttemptRaw := func() error {
			_, execErr := tx.Exec(ctx, `
				UPDATE payment_attempts SET raw=raw || $2::jsonb, updated_at=now()
				WHERE id=$1`, ev.AttemptID, rawJSON)
			return execErr
		}
		if ev.Outcome == "paid" {
			if checkoutStatus == checkoutStatusPaid {
				if attemptStatus == "paid" {
					if err := updateAttempt("paid"); err != nil {
						return err
					}
					result.Duplicate = true
					result.CheckoutStatus = checkoutStatusPaid
					return nil
				}
				var res subscriptionPaymentResult
				res, err = a.markPendingCheckoutReconciliationTx(ctx, tx, ev, checkoutStatusPaid, "duplicate_paid_checkout", false, true)
				if err != nil {
					return err
				}
				result = res
				return nil
			}
			if checkoutStatus == checkoutStatusReconciliationRequired {
				if attemptStatus == "reconciliation_required" {
					if err := updateAttempt("reconciliation_required"); err != nil {
						return err
					}
					result.Duplicate = true
					result.ReconciliationRequired = true
					result.CheckoutStatus = checkoutStatusReconciliationRequired
					return nil
				}
				// A second distinct attempt was paid on a checkout already flagged for
				// reconciliation; preserve it as another reconciliation record.
				rawJSON := jsonMapString(ev.Raw)
				if _, err := tx.Exec(ctx, `
					UPDATE payment_attempts SET status='reconciliation_required', raw=raw || $2::jsonb, updated_at=now()
					WHERE id=$1`, ev.AttemptID, rawJSON); err != nil {
					return err
				}
				var amountRaw, currency string
				if err := tx.QueryRow(ctx, `SELECT amount::text, currency FROM subscription_checkouts WHERE id=$1`, ev.CheckoutID).Scan(&amountRaw, &currency); err != nil {
					return err
				}
				reconID, _, err := a.recordPaymentReconciliationTx(ctx, tx, ev.TenantID, ev.CheckoutID, ev.AttemptID,
					"additional_payment_on_reconciliation_checkout", ev.Provider, ev.ProviderOrderID, ev.PaymentID,
					amountRaw, currency,
					map[string]any{"provider_event": ev.EventType, "provider_status": ev.Status},
					"checkout:"+ev.CheckoutID+":attempt:"+ev.AttemptID)
				if err != nil {
					return err
				}
				result.ReconciliationRequired = true
				result.CheckoutStatus = checkoutStatusReconciliationRequired
				result.ReconciliationID = reconID
				result.Reason = "additional_payment_on_reconciliation_checkout"
				return nil
			}
			if checkoutStatus != checkoutStatusPending {
				var res subscriptionPaymentResult
				res, err = a.markPendingCheckoutReconciliationTx(ctx, tx, ev, checkoutStatus, "late_payment_obsolete_checkout", true, false)
				if err != nil {
					return err
				}
				result = res
				return nil
			}
			// Pending checkout: the coupon reservation must still be valid and bound
			// to this checkout before activation.
			if crmCouponID != nil {
				redemptionID, valid, lockErr := a.lockCouponReservationForCheckoutTx(ctx, tx, ev.CheckoutID, *crmCouponID)
				_ = redemptionID
				if lockErr != nil {
					return lockErr
				}
				if !valid {
					var res subscriptionPaymentResult
					res, err = a.markPendingCheckoutReconciliationTx(ctx, tx, ev, checkoutStatusPending, "coupon_reservation_invalid", true, false)
					if err != nil {
						return err
					}
					result = res
					return nil
				}
			}
			act, err := a.activatePendingSubscriptionCheckoutTx(ctx, tx, ev.TenantID, ev.CheckoutID, ev.ProviderOrderID)
			if err != nil {
				return err
			}
			if !act.Activated {
				if act.Duplicate {
					result = act
					return nil
				}
				return invalid("checkout", "CHECKOUT_NOT_ACTIVATABLE", "This checkout cannot be activated in its current state.")
			}
			if err := updateAttempt("paid"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE payment_attempts
				SET status='cancelled', raw=raw || $2::jsonb, updated_at=now()
				WHERE subscription_checkout_id=$1 AND id<>$3 AND status IN ('created','pending')`,
				ev.CheckoutID, jsonMapString(map[string]any{"cancelled_reason": "another_attempt_paid"}), ev.AttemptID); err != nil {
				return err
			}
			result = act
			return nil
		}
		if ev.Outcome == "pending" {
			if err := mergeAttemptRaw(); err != nil {
				return err
			}
			result.CheckoutStatus = checkoutStatus
			return nil
		}
		// Failed/cancelled/expired event: never regress an already settled or
		// reconciliation-required payment attempt.
		if attemptStatus == "paid" || attemptStatus == "reconciliation_required" {
			if err := mergeAttemptRaw(); err != nil {
				return err
			}
			result.Duplicate = true
			result.CheckoutStatus = checkoutStatus
			return nil
		}
		targetAttemptStatus := map[string]string{
			"failed": "failed", "cancelled": "cancelled", "expired": "expired",
		}[ev.Outcome]
		if targetAttemptStatus == "" {
			targetAttemptStatus = "failed"
		}
		if checkoutStatus == checkoutStatusPaid || checkoutStatus == checkoutStatusReconciliationRequired {
			// Delayed failed/cancelled/expired event on an already settled checkout:
			// record attempt outcome without touching checkout/invoice/quota.
			if err := updateAttempt(targetAttemptStatus); err != nil {
				return err
			}
			result.CheckoutStatus = checkoutStatus
			return nil
		}
		if checkoutStatus != checkoutStatusPending {
			if err := updateAttempt(targetAttemptStatus); err != nil {
				return err
			}
			result.Duplicate = true
			result.CheckoutStatus = checkoutStatus
			return nil
		}
		if err := updateAttempt(targetAttemptStatus); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE payment_attempts
			SET status='cancelled', raw=raw || $2::jsonb, updated_at=now()
			WHERE subscription_checkout_id=$1 AND id<>$3 AND status IN ('created','pending')`,
			ev.CheckoutID, jsonMapString(map[string]any{"cancelled_reason": "checkout_" + ev.Outcome}), ev.AttemptID); err != nil {
			return err
		}
		closingStatus := map[string]string{
			"failed": checkoutStatusFailed, "cancelled": checkoutStatusCancelled, "expired": checkoutStatusExpired,
		}[ev.Outcome]
		if closingStatus == "" {
			closingStatus = checkoutStatusFailed
		}
		if _, err := tx.Exec(ctx, `
			UPDATE subscription_checkouts
			SET status=$2, status_reason=$3, updated_at=now()
			WHERE id=$1`, ev.CheckoutID, closingStatus, "provider_"+ev.Outcome); err != nil {
			return err
		}
		redemptionStatus := "cancelled"
		paymentStatus := "not_applicable"
		if ev.Outcome == "expired" {
			redemptionStatus = "expired"
		} else if ev.Outcome == "failed" {
			paymentStatus = "failed"
		}
		if _, err := a.releaseCheckoutCouponReservationTx(ctx, tx, ev.CheckoutID, redemptionStatus, paymentStatus,
			"payment_event_"+ev.Outcome, map[string]any{"provider_event": ev.EventType, "provider_status": ev.Status}); err != nil {
			return err
		}
		tenant := ev.TenantID
		entityID := ev.CheckoutID
		if err := audit.Record(ctx, tx, audit.Entry{
			TenantID: &tenant, Action: "payment.checkout_" + ev.Outcome,
			EntityType: "subscription_checkout", EntityID: &entityID,
			After: map[string]any{
				"status": closingStatus, "attempt_id": ev.AttemptID, "provider": ev.Provider,
				"provider_order_id": ev.ProviderOrderID, "provider_event": ev.EventType,
				"provider_status": ev.Status, "quota_released": true,
			},
			Reason: "provider_" + ev.Outcome, CorrelationID: correlationID(ctx),
		}); err != nil {
			return err
		}
		result.CheckoutStatus = closingStatus
		return nil
	})
	return result, err
}

// compensatePendingCheckout closes an uncommitted/failed-provider checkout and
// releases any coupon reservation. When enqueueReconciliation is true, it also
// records an open provider-order reconciliation because a failed/timeout
// provider call may still have created a remote order.
func (a *API) compensatePendingCheckout(ctx context.Context, tenantID, checkoutID, provider, reason, newStatus string, enqueueReconciliation bool, providerOrderID string, details map[string]any) error {
	return database.WithTx(ctx, a.pool, func(tx pgx.Tx) error {
		if err := lockTenantSubscriptionLifecycle(ctx, tx, tenantID); err != nil {
			return err
		}
		var status, amountRaw, currency string
		err := tx.QueryRow(ctx, `
			SELECT status, amount::text, currency
			FROM subscription_checkouts
			WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, checkoutID, tenantID).
			Scan(&status, &amountRaw, &currency)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if status != checkoutStatusPending {
			if !enqueueReconciliation {
				return nil
			}
			// The provider call may have created a remote order even though this
			// checkout changed state before persistence. Preserve the order
			// reference in a committed reconciliation without mutating the
			// current checkout/attempt/reservation state.
			reconReason := "provider_order_unresolved"
			reconOrderID, idempotencyKey := compensationReconciliationIdentity(checkoutID, providerOrderID)
			reconDetails := map[string]any{
				"provider_order_creation_outcome_unknown": true,
				"provider_receipt_checkout_id":            checkoutID,
				"reason":                                  reason,
				"checkout_status":                         status,
				"checkout_state_preserved":                true,
			}
			for k, v := range details {
				reconDetails[k] = v
			}
			if reconOrderID != "" {
				reconReason = "provider_order_created_checkout_not_pending"
				reconDetails["provider_order_id"] = reconOrderID
			}
			reconID, created, err := a.recordCompensationReconciliationTx(ctx, tx, tenantID, checkoutID,
				provider, reconOrderID, reconReason, idempotencyKey, amountRaw, currency, reconDetails)
			if err != nil {
				return err
			}
			if !created {
				// The durable reconciliation identity already exists; repeated
				// compensation must not append duplicate audit events.
				return nil
			}
			tenant := tenantID
			entityID := checkoutID
			return audit.Record(ctx, tx, audit.Entry{
				TenantID: &tenant, Action: "payment.checkout_compensated",
				EntityType: "subscription_checkout", EntityID: &entityID,
				After: map[string]any{
					"status": status, "reason": reason, "provider": provider,
					"provider_order_id": reconOrderID, "reconciliation_id": reconID,
					"details": reconDetails, "checkout_state_preserved": true,
				},
				Reason: reason, CorrelationID: correlationID(ctx),
			})
		}
		if newStatus == "" {
			newStatus = checkoutStatusFailed
		}
		if _, err := tx.Exec(ctx, `
			UPDATE subscription_checkouts
			SET status=$2, status_reason=$3, updated_at=now()
			WHERE id=$1`, checkoutID, newStatus, reason); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE payment_attempts
			SET status='cancelled', raw=raw || $2::jsonb, updated_at=now()
			WHERE subscription_checkout_id=$1 AND status IN ('created','pending')`,
			checkoutID, jsonMapString(map[string]any{"cancelled_reason": reason})); err != nil {
			return err
		}
		if _, err := a.releaseCheckoutCouponReservationTx(ctx, tx, checkoutID, "cancelled", "not_applicable",
			reason, map[string]any{"provider": provider}); err != nil {
			return err
		}
		reconciliationID := ""
		if enqueueReconciliation {
			reconDetails := map[string]any{
				"provider_order_creation_outcome_unknown": true,
				"provider_receipt_checkout_id":            checkoutID,
				"reason":                                  reason,
			}
			for k, v := range details {
				reconDetails[k] = v
			}
			reconOrderID, reconcileKey := compensationReconciliationIdentity(checkoutID, providerOrderID)
			if reconOrderID != "" {
				reconDetails["provider_order_id"] = reconOrderID
			}
			reconID, _, err := a.recordCompensationReconciliationTx(ctx, tx, tenantID, checkoutID,
				provider, reconOrderID, "provider_order_unresolved", reconcileKey, amountRaw, currency, reconDetails)
			if err != nil {
				return err
			}
			reconciliationID = reconID
			detailsCopy := reconDetails
			detailsCopy["reconciliation_id"] = reconciliationID
			details = detailsCopy
		}
		tenant := tenantID
		entityID := checkoutID
		if err := audit.Record(ctx, tx, audit.Entry{
			TenantID: &tenant, Action: "payment.checkout_compensated",
			EntityType: "subscription_checkout", EntityID: &entityID,
			After: map[string]any{
				"status": newStatus, "reason": reason, "provider": provider,
				"provider_order_id": strings.TrimSpace(providerOrderID), "reconciliation_id": reconciliationID,
				"details": details,
			},
			Reason: reason, CorrelationID: correlationID(ctx),
		}); err != nil {
			return err
		}
		return nil
	})
}
