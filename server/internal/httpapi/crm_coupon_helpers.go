package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/crm"
)

var errCRMCouponNotFound = errors.New("crm coupon not found")

type crmCouponCheckInput struct {
	Code                string
	PlanCode            string
	BillingFrequency    string
	Email               string
	TenantID            string
	LeadID              string
	ExcludeRedemptionID string
	Price               *decimal.Decimal
	Now                 time.Time
	ForUpdate           bool
}

type crmCouponValidation struct {
	Valid                  bool
	Reason                 string
	CouponID               string
	CouponCode             string
	CouponCampaignID       string
	CouponCampaignName     string
	Mode                   string
	DiscountType           string
	DiscountDuration       string
	DiscountValue          string
	DiscountLabel          string
	MinPurchaseAmount      *string
	MaxDiscountAmount      *string
	ApplicablePlans        []string
	ApplicableBillingFreqs []string
	TrialExtensionDays     int
	ExpiresAt              *time.Time
	PlanCode               string
	BillingFrequency       string
	PlanName               string
	Currency               string
	OriginalPrice          decimal.Decimal
	Discount               decimal.Decimal
	FinalPrice             decimal.Decimal
	LeadID                 string
}

type crmCouponSegmentFilter struct {
	BusinessCategories []string `json:"business_categories"`
	Cities             []string `json:"cities"`
	States             []string `json:"states"`
}

func containsFold(list []string, value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	for _, item := range list {
		if strings.ToLower(strings.TrimSpace(item)) == value {
			return true
		}
	}
	return false
}

// checkCRMCoupon validates a CRM coupon server-side: status, dates, plan and
// billing frequency, customer eligibility, segments, redemption limits and
// pricing. The bool result reports whether the code exists in the CRM coupon
// tables at all (false lets checkout fall back to legacy plan_coupons).
func (a *API) checkCRMCoupon(ctx context.Context, q crmQuerier, in crmCouponCheckInput) (*crmCouponValidation, bool, error) {
	code := crm.NormalizeCouponCode(in.Code)
	if code == "" {
		return nil, false, nil
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	query := `
		SELECT cp.id::text, cp.coupon_campaign_id::text, cp.code, cp.mode, cp.lead_id::text,
		       cp.assigned_to_email::text, cp.status,
		       cp.expires_at, cp.redemption_count,
		       cc.name, cc.status, cc.discount_type, cc.discount_value::text,
		       cc.min_purchase_amount::text, cc.max_discount_amount::text,
		       cc.applicable_plans, cc.applicable_billing_frequencies,
		       cc.starts_at, cc.expires_at, cc.max_redemptions, cc.max_redemptions_per_customer,
		       cc.eligible_segments, cc.new_customers_eligible, cc.existing_customers_eligible, cc.discount_duration
		FROM crm_coupons cp
		JOIN crm_coupon_campaigns cc ON cc.id=cp.coupon_campaign_id
		WHERE upper(cp.code)=upper($1)`
	if in.ForUpdate {
		query += ` FOR UPDATE OF cp, cc`
	}
	var couponID, campaignID, couponCode, mode, couponStatus, campaignName, campaignStatus string
	var discountType, discountValueRaw, discountDuration string
	var couponLeadID, couponAssignedEmail, minPurchaseRaw, maxDiscountRaw *string
	var couponExpires, startsAt, campaignExpires *time.Time
	var plansRaw, freqsRaw, segmentsRaw []byte
	var maxRedemptions, maxPerCustomer *int
	var newEligible, existingEligible bool
	var redemptionCount int
	err := q.QueryRow(ctx, query, code).Scan(
		&couponID, &campaignID, &couponCode, &mode, &couponLeadID, &couponAssignedEmail, &couponStatus,
		&couponExpires, &redemptionCount,
		&campaignName, &campaignStatus, &discountType, &discountValueRaw,
		&minPurchaseRaw, &maxDiscountRaw, &plansRaw, &freqsRaw,
		&startsAt, &campaignExpires, &maxRedemptions, &maxPerCustomer,
		&segmentsRaw, &newEligible, &existingEligible, &discountDuration)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	v := &crmCouponValidation{
		CouponID: couponID, CouponCode: couponCode, CouponCampaignID: campaignID,
		CouponCampaignName: campaignName, Mode: mode, DiscountType: discountType,
		DiscountDuration: discountDuration, LeadID: pointerString(couponLeadID),
		ExpiresAt: couponExpires,
	}
	if campaignExpires != nil && (v.ExpiresAt == nil || campaignExpires.Before(*v.ExpiresAt)) {
		v.ExpiresAt = campaignExpires
	}
	discountValue, _ := decimal.NewFromString(discountValueRaw)
	v.DiscountValue = discountValueRaw
	discountValueFloat, _ := discountValue.Float64()
	v.DiscountLabel = crm.FormatCouponDiscount(discountType, discountValueFloat)
	v.MinPurchaseAmount = minPurchaseRaw
	v.MaxDiscountAmount = maxDiscountRaw
	_ = json.Unmarshal(plansRaw, &v.ApplicablePlans)
	_ = json.Unmarshal(freqsRaw, &v.ApplicableBillingFreqs)
	var segments crmCouponSegmentFilter
	_ = json.Unmarshal(segmentsRaw, &segments)

	fail := func(reason string) (*crmCouponValidation, bool, error) {
		v.Valid = false
		v.Reason = reason
		return v, true, nil
	}
	if discountDuration == "recurring" {
		// Recurring coupon discounts remain disabled until renewal billing
		// safely re-applies discounts to renewal invoices.
		return fail("RECURRING_NOT_SUPPORTED")
	}
	if couponStatus == "revoked" {
		return fail("COUPON_REVOKED")
	}
	if couponStatus == "expired" || (couponExpires != nil && !couponExpires.After(now)) {
		return fail("COUPON_EXPIRED")
	}
	if campaignStatus != "active" {
		return fail("CAMPAIGN_NOT_ACTIVE")
	}
	if startsAt != nil && startsAt.After(now) {
		return fail("COUPON_NOT_STARTED")
	}
	if campaignExpires != nil && !campaignExpires.After(now) {
		return fail("COUPON_EXPIRED")
	}

	// Unique coupons are bound fail-closed to a stable identity:
	//   1) the immutable assigned_to_email snapshot captured at generation, or
	//   2) when that snapshot is blank, an explicit CRM conversion link between
	//      the assigned lead and the redeeming tenant.
	// The mutable crm_leads.email is never used to rebind a unique coupon.
	if mode == "unique" {
		leadRef := ""
		if couponLeadID != nil {
			leadRef = strings.TrimSpace(*couponLeadID)
		}
		if in.LeadID != "" && (leadRef == "" || in.LeadID != leadRef) {
			return fail("ASSIGNED_TO_ANOTHER_CUSTOMER")
		}
		snapshotEmail := ""
		if couponAssignedEmail != nil {
			snapshotEmail = strings.TrimSpace(*couponAssignedEmail)
		}
		if snapshotEmail != "" {
			if strings.TrimSpace(in.Email) == "" {
				return fail("COUPON_IDENTITY_REQUIRED")
			}
			if !strings.EqualFold(snapshotEmail, strings.TrimSpace(in.Email)) {
				return fail("ASSIGNED_TO_ANOTHER_CUSTOMER")
			}
			if leadRef != "" && in.TenantID != "" && in.LeadID == "" {
				var linkedLead *string
				_ = q.QueryRow(ctx, `SELECT lead_id::text FROM crm_conversions WHERE tenant_id=$1 LIMIT 1`, in.TenantID).Scan(&linkedLead)
				if linkedLead != nil && *linkedLead != "" && *linkedLead != leadRef {
					return fail("ASSIGNED_TO_ANOTHER_CUSTOMER")
				}
			}
		} else {
			if leadRef == "" {
				return fail("ASSIGNED_TO_ANOTHER_CUSTOMER")
			}
			if strings.TrimSpace(in.TenantID) == "" {
				return fail("COUPON_IDENTITY_REQUIRED")
			}
			var linked bool
			if err := q.QueryRow(ctx, `
				SELECT EXISTS(
					SELECT 1 FROM crm_conversions WHERE lead_id=$1 AND tenant_id=$2
				) OR EXISTS(
					SELECT 1 FROM crm_leads WHERE id=$1 AND conversion_tenant_id=$2
				)`, leadRef, strings.TrimSpace(in.TenantID)).Scan(&linked); err != nil {
				return nil, true, err
			}
			if !linked {
				return fail("ASSIGNED_TO_ANOTHER_CUSTOMER")
			}
		}
	}

	// Plan / billing frequency resolution and pricing.
	planCode := strings.ToLower(strings.TrimSpace(in.PlanCode))
	billingFreq := strings.ToLower(strings.TrimSpace(in.BillingFrequency))
	if planCode != "" && in.Price == nil {
		var priceRaw, currency, interval, name string
		err := q.QueryRow(ctx, `
			SELECT price::text, currency, billing_interval, name FROM plans
			WHERE lower(code)=lower($1) AND status='active'`, planCode).Scan(&priceRaw, &currency, &interval, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			return fail("PLAN_NOT_FOUND")
		}
		if err != nil {
			return nil, true, err
		}
		price, _ := decimal.NewFromString(priceRaw)
		v.PlanCode = planCode
		v.PlanName = name
		v.Currency = currency
		if billingFreq == "" {
			billingFreq = interval
		}
		v.BillingFrequency = billingFreq
		priceCopy := price
		in.Price = &priceCopy
	}
	if in.Price != nil {
		if v.PlanCode == "" {
			v.PlanCode = planCode
		}
		if v.BillingFrequency == "" {
			v.BillingFrequency = billingFreq
		}
		if len(v.ApplicablePlans) > 0 && !containsFold(v.ApplicablePlans, v.PlanCode) {
			return fail("PLAN_NOT_ELIGIBLE")
		}
		if len(v.ApplicableBillingFreqs) > 0 && !containsFold(v.ApplicableBillingFreqs, v.BillingFrequency) {
			return fail("BILLING_FREQUENCY_NOT_ELIGIBLE")
		}
		var minPurchase, maxDiscount *decimal.Decimal
		if minPurchaseRaw != nil && *minPurchaseRaw != "" {
			d, _ := decimal.NewFromString(*minPurchaseRaw)
			minPurchase = &d
		}
		if maxDiscountRaw != nil && *maxDiscountRaw != "" {
			d, _ := decimal.NewFromString(*maxDiscountRaw)
			maxDiscount = &d
		}
		pricing, reason := crm.CalculateCouponDiscount(discountType, discountValue, minPurchase, maxDiscount, *in.Price)
		if reason != "" {
			return fail(reason)
		}
		v.OriginalPrice = pricing.OriginalPrice
		v.Discount = pricing.Discount
		v.FinalPrice = pricing.FinalPrice
		v.TrialExtensionDays = pricing.TrialExtensionDays
	}

	// New/existing customer eligibility.
	if in.TenantID != "" {
		var isNew bool
		if err := q.QueryRow(ctx, `
			SELECT NOT EXISTS(SELECT 1 FROM subscription_invoices WHERE tenant_id=$1 AND status='paid')`,
			in.TenantID).Scan(&isNew); err != nil {
			return nil, true, err
		}
		if isNew && !newEligible {
			return fail("NEW_CUSTOMERS_NOT_ELIGIBLE")
		}
		if !isNew && !existingEligible {
			return fail("EXISTING_CUSTOMERS_NOT_ELIGIBLE")
		}
	}

	// Customer segment eligibility.
	if len(segments.BusinessCategories) > 0 || len(segments.Cities) > 0 || len(segments.States) > 0 {
		leadID := in.LeadID
		if leadID == "" && in.TenantID != "" {
			var linked *string
			_ = q.QueryRow(ctx, `SELECT lead_id::text FROM crm_conversions WHERE tenant_id=$1 LIMIT 1`, in.TenantID).Scan(&linked)
			if linked != nil {
				leadID = *linked
			}
		}
		if leadID == "" && in.Email != "" {
			var found *string
			_ = q.QueryRow(ctx, `SELECT id::text FROM crm_leads WHERE lower(email)=lower($1) AND merged_into_id IS NULL LIMIT 1`, in.Email).Scan(&found)
			if found != nil {
				leadID = *found
			}
		}
		if leadID == "" {
			return fail("SEGMENT_NOT_ELIGIBLE")
		}
		var category, city, state string
		if err := q.QueryRow(ctx, `
			SELECT COALESCE(c.business_category,''), COALESCE(c.city,''), COALESCE(c.state,'')
			FROM crm_leads l JOIN crm_companies c ON c.id=l.company_id WHERE l.id=$1`, leadID).
			Scan(&category, &city, &state); err != nil {
			return fail("SEGMENT_NOT_ELIGIBLE")
		}
		if len(segments.BusinessCategories) > 0 && !containsFold(segments.BusinessCategories, category) {
			return fail("SEGMENT_NOT_ELIGIBLE")
		}
		if len(segments.Cities) > 0 && !containsFold(segments.Cities, city) {
			return fail("SEGMENT_NOT_ELIGIBLE")
		}
		if len(segments.States) > 0 && !containsFold(segments.States, state) {
			return fail("SEGMENT_NOT_ELIGIBLE")
		}
	}

	// Redemption limits (counted inside the transaction lock).
	activeStatuses := `('applied','redeemed','payment_completed')`
	var totalActive int
	if err := q.QueryRow(ctx, `
		SELECT count(*) FROM crm_coupon_redemptions
		WHERE coupon_campaign_id=$1 AND redemption_status IN `+activeStatuses+`
		  AND id::text <> $2`, campaignID, in.ExcludeRedemptionID).Scan(&totalActive); err != nil {
		return nil, true, err
	}
	if maxRedemptions != nil && totalActive >= *maxRedemptions {
		return fail("REDEMPTION_LIMIT_REACHED")
	}
	perCustomer := 1
	if maxPerCustomer != nil && *maxPerCustomer > 0 {
		perCustomer = *maxPerCustomer
	}
	if in.TenantID != "" || in.Email != "" {
		var customerCount int
		if err := q.QueryRow(ctx, `
			SELECT count(*) FROM crm_coupon_redemptions
			WHERE coupon_campaign_id=$1 AND redemption_status IN `+activeStatuses+`
			  AND id::text <> $2
			  AND (($3 <> '' AND tenant_id::text=$3) OR ($4 <> '' AND lower(customer_email)=lower($4)))`,
			campaignID, in.ExcludeRedemptionID, in.TenantID, in.Email).Scan(&customerCount); err != nil {
			return nil, true, err
		}
		if customerCount >= perCustomer {
			return fail("CUSTOMER_REDEMPTION_LIMIT_REACHED")
		}
	}
	v.Valid = true
	return v, true, nil
}

func (v *crmCouponValidation) toMap() map[string]any {
	out := map[string]any{
		"valid": v.Valid, "reason": v.Reason,
		"coupon_id": v.CouponID, "coupon_code": v.CouponCode,
		"coupon_campaign_id": v.CouponCampaignID, "coupon_campaign": v.CouponCampaignName,
		"mode": v.Mode, "discount_type": v.DiscountType, "discount_duration": v.DiscountDuration,
		"discount_value": v.DiscountValue, "discount_label": v.DiscountLabel,
		"min_purchase_amount": v.MinPurchaseAmount, "max_discount_amount": v.MaxDiscountAmount,
		"applicable_plans": v.ApplicablePlans, "applicable_billing_frequencies": v.ApplicableBillingFreqs,
		"expires_at": v.ExpiresAt, "trial_extension_days": v.TrialExtensionDays,
		"plan_code": v.PlanCode, "plan_name": v.PlanName, "billing_frequency": v.BillingFrequency,
		"currency":         v.Currency,
		"original_price":   v.OriginalPrice.StringFixed(2),
		"discount":         v.Discount.StringFixed(2),
		"discount_applied": v.Discount.StringFixed(2),
		"final_price":      v.FinalPrice.StringFixed(2),
	}
	return out
}

// existingAppliedRedemptionTx finds a pending signup/checkout application for
// the same tenant and coupon so checkout updates it instead of double-counting.
func existingAppliedRedemptionTx(ctx context.Context, tx pgx.Tx, couponID, tenantID string) (string, error) {
	if tenantID == "" {
		return "", nil
	}
	var id string
	err := tx.QueryRow(ctx, `
		SELECT id::text FROM crm_coupon_redemptions
		WHERE coupon_id=$1 AND tenant_id=$2 AND redemption_status='applied'
		  AND subscription_checkout_id IS NULL
		ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, couponID, tenantID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

type crmCouponApplyInput struct {
	Code                string
	TenantID            string
	UserID              string
	LeadID              string
	Email               string
	PlanCode            string
	BillingFrequency    string
	SubscriptionID      string
	CheckoutID          string
	Price               *decimal.Decimal
	ApplyTrialExtension bool
	Now                 time.Time
	Source              string
}

// applyCRMCouponTx validates and records a coupon application in a transaction,
// locking coupon+redemption rows so concurrent customers cannot exceed limits.
// It returns (validation, redemptionID, reusedExisting, error).
func (a *API) applyCRMCouponTx(ctx context.Context, tx pgx.Tx, in crmCouponApplyInput) (*crmCouponValidation, string, bool, error) {
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	// Resolve existing pending redemption for this tenant/coupon before locking.
	excludeID := ""
	var probeCouponID string
	if in.TenantID != "" {
		_ = tx.QueryRow(ctx, `SELECT id::text FROM crm_coupons WHERE upper(code)=upper($1)`, crm.NormalizeCouponCode(in.Code)).Scan(&probeCouponID)
		if probeCouponID != "" {
			excludeID, _ = existingAppliedRedemptionTx(ctx, tx, probeCouponID, in.TenantID)
		}
	}
	v, found, err := a.checkCRMCoupon(ctx, tx, crmCouponCheckInput{
		Code: in.Code, PlanCode: in.PlanCode, BillingFrequency: in.BillingFrequency,
		Email: in.Email, TenantID: in.TenantID, LeadID: in.LeadID,
		ExcludeRedemptionID: excludeID, Price: in.Price, Now: now, ForUpdate: true,
	})
	if err != nil {
		return nil, "", false, err
	}
	if !found || v == nil || !v.Valid {
		reason := "COUPON_NOT_FOUND"
		if v != nil {
			reason = v.Reason
		}
		return v, "", false, invalid("coupon_code", reason, "This coupon cannot be applied ("+reason+").")
	}
	leadID := in.LeadID
	if leadID == "" && in.TenantID != "" {
		var linked *string
		_ = tx.QueryRow(ctx, `SELECT lead_id::text FROM crm_conversions WHERE tenant_id=$1 LIMIT 1`, in.TenantID).Scan(&linked)
		if linked != nil {
			leadID = *linked
		}
	}
	if leadID == "" && v.LeadID != "" {
		leadID = v.LeadID
	}
	var redemptionID string
	reused := false
	if excludeID != "" {
		reused = true
		redemptionID = excludeID
		if _, err := tx.Exec(ctx, `
			UPDATE crm_coupon_redemptions SET
				coupon_code=$2, lead_id=COALESCE($3::uuid, lead_id), user_id=COALESCE($4::uuid, user_id),
				subscription_id=COALESCE($5::uuid, subscription_id),
				subscription_checkout_id=COALESCE($6::uuid, subscription_checkout_id),
				customer_email=COALESCE(NULLIF($7,'')::citext, customer_email),
				plan_code=COALESCE(NULLIF($8,''), plan_code),
				billing_frequency=COALESCE(NULLIF($9,''), billing_frequency),
				original_price=$10, discount_applied=$11, final_price=$12, trial_extension_days=$13,
				redemption_status='applied', applied_at=$14, updated_at=now()
			WHERE id=$1`,
			redemptionID, v.CouponCode, nullUUIDString(leadID), nullUUIDString(in.UserID),
			nullUUIDString(in.SubscriptionID), nullUUIDString(in.CheckoutID), in.Email,
			v.PlanCode, v.BillingFrequency, v.OriginalPrice.StringFixed(2), v.Discount.StringFixed(2),
			v.FinalPrice.StringFixed(2), v.TrialExtensionDays, now); err != nil {
			return nil, "", false, err
		}
	} else {
		if err := tx.QueryRow(ctx, `
			INSERT INTO crm_coupon_redemptions
				(coupon_id, coupon_campaign_id, coupon_code, lead_id, tenant_id, user_id, subscription_id,
				 subscription_checkout_id, customer_email, plan_code, billing_frequency, original_price,
				 discount_applied, final_price, trial_extension_days, payment_status, redemption_status, metadata, applied_at)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,NULLIF($7,'')::uuid,
			        NULLIF($8,'')::uuid,NULLIF($9,'')::citext,NULLIF($10,''),NULLIF($11,''),
			        $12,$13,$14,$15,'pending','applied',$16,$17)
			RETURNING id::text`,
			v.CouponID, v.CouponCampaignID, v.CouponCode, leadID, in.TenantID, in.UserID, in.SubscriptionID,
			in.CheckoutID, in.Email, v.PlanCode, v.BillingFrequency, v.OriginalPrice.StringFixed(2),
			v.Discount.StringFixed(2), v.FinalPrice.StringFixed(2), v.TrialExtensionDays,
			stringMustJSON(map[string]any{"source": in.Source}), now).Scan(&redemptionID); err != nil {
			return nil, "", false, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE crm_coupons SET redemption_count=redemption_count+1, status='applied', updated_at=now()
			WHERE id=$1`, v.CouponID); err != nil {
			return nil, "", false, err
		}
		if leadID != "" {
			_, _ = tx.Exec(ctx, `
				UPDATE crm_coupon_assignments SET status='applied', applied_at=COALESCE(applied_at,$3), updated_at=now()
				WHERE coupon_id=$1 AND lead_id=$2 AND status NOT IN ('redeemed','revoked')`,
				v.CouponID, leadID, now)
		}
		if leadID != "" {
			_ = crmLogActivity(ctx, tx, leadID, "coupon_applied", "Coupon applied", v.CouponCode,
				map[string]any{"coupon_id": v.CouponID, "coupon_campaign_id": v.CouponCampaignID,
					"redemption_id": redemptionID, "discount": v.Discount.StringFixed(2),
					"final_price": v.FinalPrice.StringFixed(2), "source": in.Source}, nil)
		}
	}
	// Free trial extension is applied immediately on signup-style applications.
	if in.ApplyTrialExtension && v.TrialExtensionDays > 0 && in.TenantID != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE subscriptions
			SET trial_end = COALESCE(trial_end, now()) + ($2 || ' days')::interval, updated_at=now()
			WHERE tenant_id=$1 AND status='trial'`, in.TenantID, v.TrialExtensionDays); err != nil {
			return nil, "", false, err
		}
	}
	if leadID != "" {
		_, _ = recalculateEngagementScore(ctx, tx, leadID)
	}
	return v, redemptionID, reused, nil
}

func nullUUIDString(id string) any {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	return id
}

// markCRMCouponPaymentTx marks an applied coupon as redeemed and payment
// completed after the existing subscription checkout payment succeeds, links
// the CRM lead, updates attribution/campaign revenue and engagement score.
func (a *API) markCRMCouponPaymentTx(ctx context.Context, tx pgx.Tx, redemptionID, subscriptionID, checkoutID string, finalPaid decimal.Decimal, now time.Time) error {
	if redemptionID == "" {
		return nil
	}
	var couponID, campaignID, code, leadID, tenantID, paymentStatus, redemptionStatus string
	var finalPrice decimal.Decimal
	var finalPriceRaw string
	var trialExtension int
	err := tx.QueryRow(ctx, `
		SELECT coupon_id::text, coupon_campaign_id::text, coupon_code, COALESCE(lead_id::text,''),
		       COALESCE(tenant_id::text,''), payment_status, redemption_status, final_price::text, trial_extension_days
		FROM crm_coupon_redemptions WHERE id=$1 FOR UPDATE`, redemptionID).
		Scan(&couponID, &campaignID, &code, &leadID, &tenantID, &paymentStatus, &redemptionStatus, &finalPriceRaw, &trialExtension)
	if err != nil {
		return err
	}
	if redemptionStatus == "payment_completed" && paymentStatus == "paid" {
		return nil
	}
	if redemptionStatus != "applied" || paymentStatus != "pending" {
		return invalid("coupon_code", "COUPON_RESERVATION_INVALID", "Coupon redemption is not in an activatable state.")
	}
	finalPrice, _ = decimal.NewFromString(finalPriceRaw)
	revenue := finalPrice
	if finalPaid.GreaterThan(revenue) {
		// Use the discounted subscription value (final_price) for attribution;
		// finalPaid includes tax and is not recognised as subscription revenue here.
		revenue = finalPrice
	}
	if _, err := tx.Exec(ctx, `
		UPDATE crm_coupon_redemptions SET
			redemption_status='payment_completed', payment_status='paid',
			subscription_id=COALESCE($2::uuid, subscription_id),
			subscription_checkout_id=COALESCE($3::uuid, subscription_checkout_id),
			redeemed_at=COALESCE(redeemed_at,$4), payment_completed_at=COALESCE(payment_completed_at,$4), updated_at=now()
		WHERE id=$1`, redemptionID, nullUUIDString(subscriptionID), nullUUIDString(checkoutID), now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE crm_coupons SET redeemed_count=redeemed_count+1,
			status=CASE WHEN mode='unique' THEN 'redeemed' ELSE status END, updated_at=now()
		WHERE id=$1`, couponID); err != nil {
		return err
	}
	// Resolve the CRM lead via redemption, conversion link or signup attribution.
	if leadID == "" && tenantID != "" {
		var linked *string
		_ = tx.QueryRow(ctx, `SELECT lead_id::text FROM crm_conversions WHERE tenant_id=$1 LIMIT 1`, tenantID).Scan(&linked)
		if linked != nil {
			leadID = *linked
		}
	}
	if leadID == "" && tenantID != "" {
		var linked *string
		_ = tx.QueryRow(ctx, `SELECT lead_id::text FROM crm_signup_attributions WHERE tenant_id=$1 LIMIT 1`, tenantID).Scan(&linked)
		if linked != nil {
			leadID = *linked
		}
	}
	if leadID != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE crm_coupon_assignments SET status='redeemed', redeemed_at=COALESCE(redeemed_at,$3), updated_at=now()
			WHERE coupon_id=$1 AND lead_id=$2 AND status <> 'revoked'`, couponID, leadID, now); err != nil {
			return err
		}
		_ = crmLogActivity(ctx, tx, leadID, "coupon_redeemed", "Coupon redeemed", code,
			map[string]any{"coupon_id": couponID, "coupon_campaign_id": campaignID, "redemption_id": redemptionID, "final_price": finalPrice.StringFixed(2)}, nil)
		// Payment completion converts the lead if not already linked elsewhere.
		if err := a.convertLeadFromPaymentTx(ctx, tx, leadID, tenantID, code, finalPrice, now); err != nil {
			return err
		}
	}
	if tenantID != "" {
		if err := upsertCampaignPaymentConversionTx(ctx, tx, tenantID, leadID, campaignID, code, revenue, now, subscriptionID); err != nil {
			return err
		}
	}
	if leadID != "" {
		if _, err := recalculateEngagementScore(ctx, tx, leadID); err != nil {
			return err
		}
	}
	return nil
}

func upsertCampaignPaymentConversionTx(ctx context.Context, tx pgx.Tx, tenantID, leadID, couponCampaignID, couponCode string, revenue decimal.Decimal, now time.Time, subscriptionID string) error {
	var attributionID, campaignID, emailLogID, attrLeadID string
	err := tx.QueryRow(ctx, `
		SELECT id::text, COALESCE(attributed_campaign_id::text,''), COALESCE(attributed_email_log_id::text,''),
		       COALESCE(lead_id::text,'')
		FROM crm_signup_attributions WHERE tenant_id=$1 LIMIT 1`, tenantID).
		Scan(&attributionID, &campaignID, &emailLogID, &attrLeadID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if campaignID == "" {
		return nil
	}
	if leadID == "" {
		leadID = attrLeadID
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO crm_campaign_conversions
			(attribution_id, campaign_id, email_log_id, lead_id, tenant_id, conversion_type, revenue, coupon_code, occurred_at, metadata)
		VALUES ($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,$5,'payment',$6,NULLIF($7,''),$8,$9)
		ON CONFLICT (attribution_id, conversion_type) DO UPDATE SET
			revenue=EXCLUDED.revenue, coupon_code=COALESCE(EXCLUDED.coupon_code, crm_campaign_conversions.coupon_code),
			occurred_at=EXCLUDED.occurred_at, metadata=crm_campaign_conversions.metadata || EXCLUDED.metadata`,
		attributionID, campaignID, emailLogID, leadID, tenantID, revenue.StringFixed(2), couponCode, now,
		stringMustJSON(map[string]any{"coupon_campaign_id": couponCampaignID, "subscription_id": subscriptionID, "source": "coupon_payment"}))
	return err
}

// convertLeadFromPaymentTx marks a lead converted when payment completes and
// links it to the real tenant without creating an organization.
func (a *API) convertLeadFromPaymentTx(ctx context.Context, tx pgx.Tx, leadID, tenantID, couponCode string, revenue decimal.Decimal, now time.Time) error {
	if leadID == "" || tenantID == "" {
		return nil
	}
	var currentStatus string
	var existingTenant *string
	err := tx.QueryRow(ctx, `SELECT status_code, conversion_tenant_id::text FROM crm_leads WHERE id=$1 FOR UPDATE`, leadID).
		Scan(&currentStatus, &existingTenant)
	if err != nil {
		return err
	}
	if existingTenant != nil && *existingTenant != "" && *existingTenant != tenantID {
		return nil // never overwrite an existing conversion to a different tenant
	}
	var planCode, planName *string
	var priceRaw string
	err = tx.QueryRow(ctx, `
		SELECT pl.code, pl.name, pl.price::text FROM subscriptions s JOIN plans pl ON pl.id=s.plan_id
		WHERE s.tenant_id=$1 ORDER BY s.created_at DESC LIMIT 1`, tenantID).Scan(&planCode, &planName, &priceRaw)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE crm_leads SET
			status_code='converted', converted_at=COALESCE(converted_at,$2),
			conversion_tenant_id=COALESCE(conversion_tenant_id,$3::uuid),
			payment_status='paid', subscription_value=COALESCE($4::numeric, subscription_value),
			conversion_plan_code=COALESCE(conversion_plan_code,$5),
			conversion_plan_name=COALESCE(conversion_plan_name,$6),
			acquisition_source=COALESCE(acquisition_source, source),
			milestones = milestones || jsonb_build_object('first_payment_received',
				COALESCE(milestones->>'first_payment_received', to_char($2 AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'))),
			updated_at=now()
		WHERE id=$1`, leadID, now, tenantID, nullableDecimal(revenue), planCode, planName); err != nil {
		return err
	}
	if currentStatus != "converted" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO crm_lead_status_history (lead_id, from_status_code, to_status_code, reason, changed_at)
			VALUES ($1,$2,'converted','Payment completed for coupon/subscription',$3)`, leadID, currentStatus, now); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO crm_conversions (lead_id, tenant_id, plan_code, plan_name, subscription_value, payment_status, acquisition_source, converted_at)
		VALUES ($1,$2,$3,$4,$5,'paid',NULL,$6)
		ON CONFLICT (lead_id) DO UPDATE SET
			tenant_id=EXCLUDED.tenant_id, payment_status='paid',
			subscription_value=COALESCE(EXCLUDED.subscription_value, crm_conversions.subscription_value),
			converted_at=COALESCE(crm_conversions.converted_at, EXCLUDED.converted_at)`,
		leadID, tenantID, planCode, planName, nullableDecimal(revenue), now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE crm_campaign_recipients SET status='stopped', stop_reason='converted', updated_at=now()
		WHERE lead_id=$1 AND status IN ('active','pending','paused')`, leadID); err != nil {
		return err
	}
	_ = crmLogActivity(ctx, tx, leadID, "payment_completed", "Payment completed", couponCode,
		map[string]any{"coupon_code": couponCode, "tenant_id": tenantID, "revenue": revenue.StringFixed(2)}, nil)
	_ = crmLogActivity(ctx, tx, leadID, "conversion", "Converted to customer (payment completed)", couponCode,
		map[string]any{"tenant_id": tenantID, "revenue": revenue.StringFixed(2), "source": "payment"}, nil)
	if _, err := tx.Exec(ctx, `
		UPDATE crm_campaign_conversions cc SET revenue=GREATEST(cc.revenue, $2)
		FROM crm_signup_attributions sa
		WHERE cc.attribution_id=sa.id AND cc.conversion_type='payment' AND sa.lead_id=$1`, leadID, revenue.StringFixed(2)); err != nil {
		return err
	}
	return nil
}

func nullableDecimal(d decimal.Decimal) any {
	if d.IsZero() {
		return nil
	}
	return d.StringFixed(2)
}
