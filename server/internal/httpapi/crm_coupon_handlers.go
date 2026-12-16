package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

type couponCampaignInput struct {
	Name                      string          `json:"name"`
	Description               string          `json:"description"`
	Mode                      string          `json:"mode"`
	CodePrefix                string          `json:"code_prefix"`
	SharedCode                string          `json:"shared_code"`
	DiscountType              string          `json:"discount_type"`
	DiscountValue             string          `json:"discount_value"`
	MinPurchaseAmount         *string         `json:"min_purchase_amount"`
	MaxDiscountAmount         *string         `json:"max_discount_amount"`
	ApplicablePlans           []string        `json:"applicable_plans"`
	ApplicableBillingFreqs    []string        `json:"applicable_billing_frequencies"`
	StartsAt                  string          `json:"starts_at"`
	ExpiresAt                 string          `json:"expires_at"`
	MaxRedemptions            *int            `json:"max_redemptions"`
	MaxRedemptionsPerCustomer *int            `json:"max_redemptions_per_customer"`
	EligibleSegments          json.RawMessage `json:"eligible_segments"`
	NewCustomersEligible      *bool           `json:"new_customers_eligible"`
	ExistingCustomersEligible *bool           `json:"existing_customers_eligible"`
	DiscountDuration          string          `json:"discount_duration"`
	Status                    string          `json:"status"`
}

func normalizeCouponCampaignInput(in *couponCampaignInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return invalid("name", "REQUIRED", "Coupon campaign name is required.")
	}
	in.Mode = strings.ToLower(strings.TrimSpace(in.Mode))
	if in.Mode == "" {
		in.Mode = "shared"
	}
	if in.Mode != "shared" && in.Mode != "unique" {
		return invalid("mode", "INVALID", "Mode must be shared or unique.")
	}
	in.CodePrefix = crm.NormalizeCouponPrefix(in.CodePrefix)
	if len(in.CodePrefix) > 20 {
		return invalid("code_prefix", "TOO_LONG", "Coupon prefix must be 20 characters or fewer.")
	}
	in.SharedCode = crm.NormalizeCouponCode(in.SharedCode)
	if in.SharedCode != "" {
		if len(in.SharedCode) < 2 || len(in.SharedCode) > 60 {
			return invalid("shared_code", "INVALID", "Shared coupon code must be between 2 and 60 characters.")
		}
		for _, r := range in.SharedCode {
			if !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
				return invalid("shared_code", "INVALID", "Use letters, numbers, hyphens or underscores.")
			}
		}
	}
	if in.DiscountType == "" {
		in.DiscountType = "percentage"
	}
	switch in.DiscountType {
	case "percentage", "fixed", "free_trial_extension", "fixed_intro_price":
	default:
		return invalid("discount_type", "INVALID", "Discount type must be percentage, fixed, free_trial_extension or fixed_intro_price.")
	}
	value, err := decimal.NewFromString(strings.TrimSpace(in.DiscountValue))
	if err != nil || value.IsNegative() {
		return invalid("discount_value", "INVALID", "Discount value must be a non-negative number.")
	}
	if in.DiscountType == "percentage" && value.GreaterThan(decimal.NewFromInt(100)) {
		return invalid("discount_value", "OUT_OF_RANGE", "Percentage discount cannot exceed 100%.")
	}
	if in.DiscountType == "free_trial_extension" {
		if value.LessThanOrEqual(decimal.Zero) || !value.Equal(decimal.NewFromInt(value.IntPart())) || value.GreaterThan(decimal.NewFromInt(3650)) {
			return invalid("discount_value", "INVALID", "Free trial extension must be a whole number of days between 1 and 3650.")
		}
	}
	if in.DiscountType == "fixed_intro_price" && value.GreaterThan(decimal.NewFromInt(10000000)) {
		return invalid("discount_value", "OUT_OF_RANGE", "Introductory price is too large.")
	}
	in.DiscountValue = value.StringFixed(2)
	for _, raw := range []*string{in.MinPurchaseAmount, in.MaxDiscountAmount} {
		if raw == nil || strings.TrimSpace(*raw) == "" {
			continue
		}
		d, err := decimal.NewFromString(strings.TrimSpace(*raw))
		if err != nil || d.IsNegative() {
			return invalid("min_purchase_amount", "INVALID", "Minimum purchase and maximum discount must be non-negative numbers.")
		}
		*raw = d.StringFixed(2)
	}
	for i := range in.ApplicablePlans {
		in.ApplicablePlans[i] = strings.ToLower(strings.TrimSpace(in.ApplicablePlans[i]))
	}
	for i := range in.ApplicableBillingFreqs {
		in.ApplicableBillingFreqs[i] = strings.ToLower(strings.TrimSpace(in.ApplicableBillingFreqs[i]))
		validFreq := map[string]bool{"monthly": true, "quarterly": true, "semi_annual": true, "annual": true, "yearly": true, "one_time": true}
		if !validFreq[in.ApplicableBillingFreqs[i]] {
			return invalid("applicable_billing_frequencies", "INVALID", "Billing frequency is not supported.")
		}
	}
	if _, err := parseCouponTime(in.StartsAt); err != nil {
		return invalid("starts_at", "INVALID", "Start date is invalid.")
	}
	if _, err := parseCouponTime(in.ExpiresAt); err != nil {
		return invalid("expires_at", "INVALID", "Expiration date is invalid.")
	}
	if in.MaxRedemptions != nil && *in.MaxRedemptions < 0 {
		return invalid("max_redemptions", "INVALID", "Maximum redemptions cannot be negative.")
	}
	if in.MaxRedemptionsPerCustomer != nil && *in.MaxRedemptionsPerCustomer < 1 {
		return invalid("max_redemptions_per_customer", "INVALID", "Maximum redemptions per customer must be at least 1.")
	}
	if in.DiscountDuration == "" {
		in.DiscountDuration = "one_time"
	}
	if in.DiscountDuration == "recurring" {
		return invalid("discount_duration", "RECURRING_NOT_SUPPORTED", "Recurring coupon discounts are disabled until renewal billing integration supports them.")
	}
	if in.DiscountDuration != "one_time" {
		return invalid("discount_duration", "INVALID", "Discount duration must be one_time.")
	}
	if in.Status == "" {
		in.Status = "draft"
	}
	switch in.Status {
	case "draft", "active", "paused", "expired", "cancelled":
	default:
		return invalid("status", "INVALID", "Coupon campaign status is invalid.")
	}
	if len(in.EligibleSegments) == 0 {
		in.EligibleSegments = json.RawMessage(`{}`)
	}
	var seg map[string]any
	if err := json.Unmarshal(in.EligibleSegments, &seg); err != nil {
		return invalid("eligible_segments", "INVALID", "Eligible segments must be a JSON object.")
	}
	return nil
}

func timePtrFromRaw(raw string) (*time.Time, error) {
	return parseCouponTime(raw)
}

const couponCampaignSelect = `
	SELECT cc.id::text AS id, cc.name, cc.description, cc.mode, cc.code_prefix,
	       cc.discount_type, cc.discount_value::float8 AS discount_value,
	       cc.min_purchase_amount::float8 AS min_purchase_amount,
	       cc.max_discount_amount::float8 AS max_discount_amount,
	       cc.applicable_plans, cc.applicable_billing_frequencies,
	       cc.starts_at, cc.expires_at, cc.max_redemptions, cc.max_redemptions_per_customer,
	       cc.eligible_segments, cc.new_customers_eligible, cc.existing_customers_eligible,
	       cc.discount_duration, cc.status, cc.created_at, cc.updated_at,
	       (SELECT code FROM crm_coupons WHERE coupon_campaign_id=cc.id AND mode='shared' ORDER BY created_at LIMIT 1) AS shared_coupon_code,
	       (SELECT count(*) FROM crm_coupons WHERE coupon_campaign_id=cc.id) AS coupons_generated,
	       (SELECT count(*) FROM crm_coupon_assignments a WHERE a.coupon_campaign_id=cc.id) AS assignments,
	       (SELECT count(*) FROM crm_coupon_assignments a WHERE a.coupon_campaign_id=cc.id AND a.emailed_at IS NOT NULL) AS emailed,
	       (SELECT count(*) FROM crm_coupon_assignments a WHERE a.coupon_campaign_id=cc.id AND a.clicked_at IS NOT NULL) AS viewed,
	       (SELECT count(*) FROM crm_coupon_redemptions r WHERE r.coupon_campaign_id=cc.id) AS applied,
	       (SELECT count(*) FROM crm_coupon_redemptions r WHERE r.coupon_campaign_id=cc.id AND r.redemption_status IN ('redeemed','payment_completed')) AS redeemed,
	       (SELECT count(*) FROM crm_coupon_redemptions r WHERE r.coupon_campaign_id=cc.id AND r.payment_status='paid') AS payments_completed,
	       (SELECT COALESCE(sum(r.final_price),0)::float8 FROM crm_coupon_redemptions r WHERE r.coupon_campaign_id=cc.id AND r.payment_status='paid') AS revenue
	FROM crm_coupon_campaigns cc`

func (a *API) handleCRMListCouponCampaigns(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, couponCampaignSelect+` ORDER BY cc.created_at DESC LIMIT 300`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) loadCouponCampaign(ctx context.Context, id string) (map[string]any, error) {
	campaign, err := queryOneMap(ctx, a.pool, couponCampaignSelect+` WHERE cc.id=$1`, id)
	if err != nil {
		return nil, err
	}
	coupons, err := queryMaps(ctx, a.pool, `
		SELECT c.id::text AS id, c.coupon_campaign_id::text AS coupon_campaign_id, c.code, c.mode,
		       c.lead_id::text AS lead_id, l.lead_number, co.name AS company_name,
		       c.email_campaign_id::text AS email_campaign_id, c.email_log_id::text AS email_log_id,
		       c.assigned_to_email::text AS assigned_to_email, c.expires_at, c.status,
		       c.redemption_count, c.redeemed_count, c.created_at,
		       a.id::text AS assignment_id, a.status AS assignment_status, a.assigned_at, a.emailed_at,
		       a.clicked_at, a.applied_at, a.redeemed_at
		FROM crm_coupons c
		LEFT JOIN crm_leads l ON l.id=c.lead_id
		LEFT JOIN crm_companies co ON co.id=l.company_id
		LEFT JOIN crm_coupon_assignments a ON a.coupon_id=c.id AND a.lead_id=c.lead_id
		WHERE c.coupon_campaign_id=$1 ORDER BY c.created_at DESC LIMIT 1000`, id)
	if err != nil {
		return nil, err
	}
	redemptions, err := queryMaps(ctx, a.pool, `
		SELECT r.id::text AS id, r.coupon_code, r.lead_id::text AS lead_id, l.lead_number,
		       r.tenant_id::text AS tenant_id, t.display_name AS tenant_name,
		       r.user_id::text AS user_id, r.customer_email::text AS customer_email,
		       r.subscription_id::text AS subscription_id, r.subscription_checkout_id::text AS subscription_checkout_id,
		       r.plan_code, r.billing_frequency, r.original_price::float8 AS original_price,
		       r.discount_applied::float8 AS discount_applied, r.final_price::float8 AS final_price,
		       r.trial_extension_days, r.payment_status, r.redemption_status,
		       r.applied_at, r.redeemed_at, r.payment_completed_at
		FROM crm_coupon_redemptions r
		LEFT JOIN crm_leads l ON l.id=r.lead_id
		LEFT JOIN tenants t ON t.id=r.tenant_id
		WHERE r.coupon_campaign_id=$1 ORDER BY r.created_at DESC LIMIT 500`, id)
	if err != nil {
		return nil, err
	}
	campaign["coupons"] = coupons
	campaign["redemptions"] = redemptions
	return campaign, nil
}

func (a *API) handleCRMCreateCouponCampaign(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	ctx := r.Context()
	var in couponCampaignInput
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := normalizeCouponCampaignInput(&in); err != nil {
		a.fail(w, r, err)
		return
	}
	startsAt, _ := timePtrFromRaw(in.StartsAt)
	expiresAt, _ := timePtrFromRaw(in.ExpiresAt)
	if startsAt != nil && expiresAt != nil && expiresAt.Before(*startsAt) {
		a.fail(w, r, invalid("expires_at", "DATE_ORDER", "Expiration date must not precede the start date."))
		return
	}
	for _, code := range in.ApplicablePlans {
		if code == "" {
			continue
		}
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM plans WHERE lower(code)=lower($1))`, code).Scan(&exists); err != nil {
			a.fail(w, r, err)
			return
		}
		if !exists {
			a.fail(w, r, invalid("applicable_plans", "UNKNOWN_PLAN", "Plan "+code+" does not exist."))
			return
		}
	}
	if in.MaxRedemptionsPerCustomer == nil {
		v := 1
		in.MaxRedemptionsPerCustomer = &v
	}
	if in.NewCustomersEligible == nil {
		v := true
		in.NewCustomersEligible = &v
	}
	if in.ExistingCustomersEligible == nil {
		v := true
		in.ExistingCustomersEligible = &v
	}
	plansJSON, _ := json.Marshal(in.ApplicablePlans)
	freqsJSON, _ := json.Marshal(in.ApplicableBillingFreqs)
	if in.ApplicablePlans == nil {
		plansJSON = []byte("[]")
	}
	if in.ApplicableBillingFreqs == nil {
		freqsJSON = []byte("[]")
	}
	var campaignID, sharedCode string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO crm_coupon_campaigns
				(name, description, mode, code_prefix, discount_type, discount_value, min_purchase_amount,
				 max_discount_amount, applicable_plans, applicable_billing_frequencies, starts_at, expires_at,
				 max_redemptions, max_redemptions_per_customer, eligible_segments, new_customers_eligible,
				 existing_customers_eligible, discount_duration, status, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,'')::numeric,NULLIF($8,'')::numeric,$9::jsonb,$10::jsonb,$11,$12,
			        $13,$14,$15::jsonb,$16,$17,$18,$19,$20)
			RETURNING id::text`,
			in.Name, nullableString(in.Description), in.Mode, nullableString(in.CodePrefix), in.DiscountType,
			in.DiscountValue, stringOrEmpty(in.MinPurchaseAmount), stringOrEmpty(in.MaxDiscountAmount),
			string(plansJSON), string(freqsJSON), startsAt, expiresAt, in.MaxRedemptions,
			*in.MaxRedemptionsPerCustomer, string(in.EligibleSegments), *in.NewCustomersEligible,
			*in.ExistingCustomersEligible, in.DiscountDuration, in.Status, p.User.ID).Scan(&campaignID); err != nil {
			return err
		}
		// Shared campaigns get a single shared coupon immediately.
		if in.Mode == "shared" {
			code := in.SharedCode
			if code == "" {
				code = crm.GenerateCouponCode(in.CodePrefix, 4)
			}
			if err := tx.QueryRow(ctx, `
				INSERT INTO crm_coupons (coupon_campaign_id, code, mode, expires_at, status)
				VALUES ($1,$2,'shared',$3,'active') RETURNING code`, campaignID, code, expiresAt).Scan(&sharedCode); err != nil {
				if isUniqueCouponErr(err) {
					return invalid("shared_code", "EXISTS", "A coupon with this code already exists.")
				}
				return err
			}
		}
		return crmAudit(r.Context(), tx, p, "crm.coupon_campaign_created", "crm_coupon_campaign", campaignID, nil,
			map[string]any{"name": in.Name, "mode": in.Mode, "shared_code": sharedCode, "status": in.Status}, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	data, err := a.loadCouponCampaign(r.Context(), campaignID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, data, nil)
}

func stringOrEmpty(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func isUniqueCouponErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "23505") || strings.Contains(msg, "duplicate key")
}

func (a *API) handleCRMUpdateCouponCampaign(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req map[string]json.RawMessage
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	allowed := map[string]bool{
		"name": true, "description": true, "status": true, "starts_at": true, "expires_at": true,
		"max_redemptions": true, "max_redemptions_per_customer": true, "new_customers_eligible": true,
		"existing_customers_eligible": true, "eligible_segments": true, "applicable_plans": true,
		"applicable_billing_frequencies": true, "min_purchase_amount": true, "max_discount_amount": true,
		"discount_duration": true, "discount_value": true, "discount_type": true,
	}
	for key := range req {
		if !allowed[key] {
			a.fail(w, r, invalid(key, "UNKNOWN_FIELD", "Field cannot be updated."))
			return
		}
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		before, err := queryOneMap(r.Context(), tx, couponCampaignSelect+` WHERE cc.id=$1 FOR UPDATE OF cc`, id)
		if err != nil {
			return err
		}
		sets := []string{}
		args := []any{id}
		add := func(column string, value any, cast string) {
			args = append(args, value)
			sets = append(sets, column+"=$"+itoa(len(args))+cast)
		}
		if raw, ok := req["name"]; ok {
			var v string
			_ = json.Unmarshal(raw, &v)
			if strings.TrimSpace(v) == "" {
				return invalid("name", "REQUIRED", "Name cannot be empty.")
			}
			add("name", strings.TrimSpace(v), "")
		}
		if raw, ok := req["description"]; ok {
			var v string
			_ = json.Unmarshal(raw, &v)
			add("description", nullableString(v), "")
		}
		if raw, ok := req["status"]; ok {
			var v string
			_ = json.Unmarshal(raw, &v)
			switch v {
			case "draft", "active", "paused", "expired", "cancelled":
			default:
				return invalid("status", "INVALID", "Coupon campaign status is invalid.")
			}
			add("status", v, "")
		}
		if raw, ok := req["starts_at"]; ok {
			var v string
			_ = json.Unmarshal(raw, &v)
			t, _ := parseCouponTime(v)
			add("starts_at", t, "")
		}
		if raw, ok := req["expires_at"]; ok {
			var v string
			_ = json.Unmarshal(raw, &v)
			t, _ := parseCouponTime(v)
			add("expires_at", t, "")
		}
		if raw, ok := req["max_redemptions"]; ok {
			var v *int
			_ = json.Unmarshal(raw, &v)
			if v != nil && *v < 0 {
				return invalid("max_redemptions", "INVALID", "Maximum redemptions cannot be negative.")
			}
			add("max_redemptions", v, "")
		}
		if raw, ok := req["max_redemptions_per_customer"]; ok {
			var v int
			_ = json.Unmarshal(raw, &v)
			if v < 1 {
				return invalid("max_redemptions_per_customer", "INVALID", "Must be at least 1.")
			}
			add("max_redemptions_per_customer", v, "")
		}
		if raw, ok := req["new_customers_eligible"]; ok {
			var v bool
			_ = json.Unmarshal(raw, &v)
			add("new_customers_eligible", v, "")
		}
		if raw, ok := req["existing_customers_eligible"]; ok {
			var v bool
			_ = json.Unmarshal(raw, &v)
			add("existing_customers_eligible", v, "")
		}
		if raw, ok := req["eligible_segments"]; ok {
			add("eligible_segments", string(raw), "::jsonb")
		}
		if raw, ok := req["applicable_plans"]; ok {
			add("applicable_plans", string(raw), "::jsonb")
		}
		if raw, ok := req["applicable_billing_frequencies"]; ok {
			add("applicable_billing_frequencies", string(raw), "::jsonb")
		}
		if raw, ok := req["min_purchase_amount"]; ok {
			var v *string
			_ = json.Unmarshal(raw, &v)
			add("min_purchase_amount", nullableString(stringOrEmpty(v)), "::numeric")
		}
		if raw, ok := req["max_discount_amount"]; ok {
			var v *string
			_ = json.Unmarshal(raw, &v)
			add("max_discount_amount", nullableString(stringOrEmpty(v)), "::numeric")
		}
		if raw, ok := req["discount_duration"]; ok {
			var v string
			_ = json.Unmarshal(raw, &v)
			if v == "recurring" {
				return invalid("discount_duration", "RECURRING_NOT_SUPPORTED", "Recurring coupon discounts are disabled until renewal billing integration supports them.")
			}
			if v != "one_time" {
				return invalid("discount_duration", "INVALID", "Discount duration must be one_time.")
			}
			add("discount_duration", v, "::varchar")
		}
		if len(sets) == 0 {
			return invalid("body", "EMPTY", "No changes supplied.")
		}
		query := `UPDATE crm_coupon_campaigns SET ` + strings.Join(sets, ", ") + `, updated_at=now() WHERE id=$1`
		if _, err := tx.Exec(r.Context(), query, args...); err != nil {
			return err
		}
		// Keep coupon expiry aligned with campaign expiry.
		if raw, ok := req["expires_at"]; ok {
			var v string
			_ = json.Unmarshal(raw, &v)
			t, _ := parseCouponTime(v)
			_, _ = tx.Exec(r.Context(), `UPDATE crm_coupons SET expires_at=$2 WHERE coupon_campaign_id=$1 AND (mode='shared' OR status='active')`, id, t)
		}
		return crmAudit(r.Context(), tx, p, "crm.coupon_campaign_updated", "crm_coupon_campaign", id, before, req, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	data, err := a.loadCouponCampaign(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, data, nil)
}

func (a *API) handleCRMGetCouponCampaign(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	data, err := a.loadCouponCampaign(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, data, nil)
}

func (a *API) handleCRMGenerateCoupons(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	ctx := r.Context()
	campaignID := r.PathValue("id")
	var req struct {
		LeadIDs         []string `json:"lead_ids"`
		EmailCampaignID string   `json:"email_campaign_id"`
		EmailLogID      string   `json:"email_log_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.LeadIDs) == 0 {
		a.fail(w, r, invalid("lead_ids", "REQUIRED", "Select at least one lead."))
		return
	}
	if len(req.LeadIDs) > 1000 {
		a.fail(w, r, invalid("lead_ids", "TOO_MANY", "Generate coupons for at most 1000 leads at a time."))
		return
	}
	if !validUUIDOrEmpty(req.EmailCampaignID) || !validUUIDOrEmpty(req.EmailLogID) {
		a.fail(w, r, invalid("lead_ids", "INVALID", "Campaign or email id is invalid."))
		return
	}
	type generated struct {
		CouponID     string `json:"coupon_id"`
		Code         string `json:"code"`
		LeadID       string `json:"lead_id"`
		AssignmentID string `json:"assignment_id"`
		Status       string `json:"status"`
		Created      bool   `json:"created"`
	}
	var out []generated
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var mode, status, prefix string
		var expiresAt *time.Time
		if err := tx.QueryRow(r.Context(), `
			SELECT mode, status, COALESCE(code_prefix,''), expires_at
			FROM crm_coupon_campaigns WHERE id=$1 FOR UPDATE`, campaignID).
			Scan(&mode, &status, &prefix, &expiresAt); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errNotFound
			}
			return err
		}
		if status != "draft" && status != "active" {
			return invalid("status", "INVALID_STATE", "Coupons can only be generated for draft or active coupon campaigns.")
		}
		for _, leadID := range req.LeadIDs {
			if !validUUIDOrEmpty(leadID) || leadID == "" {
				return invalid("lead_ids", "INVALID", "Lead id is invalid.")
			}
			var contactEmail *string
			if err := tx.QueryRow(r.Context(), `SELECT email::text FROM crm_leads WHERE id=$1 AND merged_into_id IS NULL`, leadID).Scan(&contactEmail); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return invalid("lead_ids", "NOT_FOUND", "One of the selected leads does not exist.")
				}
				return err
			}
			var couponID, code string
			var created bool
			var err error
			if mode == "shared" {
				err := tx.QueryRow(ctx, `
					SELECT id::text, code FROM crm_coupons
					WHERE coupon_campaign_id=$1 AND mode='shared' ORDER BY created_at LIMIT 1`, campaignID).Scan(&couponID, &code)
				if errors.Is(err, pgx.ErrNoRows) {
					for attempt := 0; attempt < 5; attempt++ {
						code = crm.GenerateCouponCode(prefix, 4)
						err = tx.QueryRow(ctx, `
							INSERT INTO crm_coupons (coupon_campaign_id, code, mode, expires_at, status)
							VALUES ($1,$2,'shared',$3,'active') RETURNING id::text`, campaignID, code, expiresAt).Scan(&couponID)
						if err == nil {
							break
						}
						if !isUniqueCouponErr(err) {
							return err
						}
					}
					if err != nil {
						return err
					}
				} else if err != nil {
					return err
				}
			} else {
				err := tx.QueryRow(ctx, `
					SELECT id::text, code FROM crm_coupons
					WHERE coupon_campaign_id=$1 AND mode='unique' AND lead_id=$2`, campaignID, leadID).Scan(&couponID, &code)
				if errors.Is(err, pgx.ErrNoRows) {
					created = true
					for attempt := 0; attempt < 8; attempt++ {
						code = crm.GenerateCouponCode(prefix, 5)
						err = tx.QueryRow(ctx, `
							INSERT INTO crm_coupons
								(coupon_campaign_id, code, mode, lead_id, email_campaign_id, assigned_to_email, expires_at, status)
							VALUES ($1,$2,'unique',$3,NULLIF($4,'')::uuid,$5::citext,$6,'assigned')
							RETURNING id::text`, campaignID, code, leadID, req.EmailCampaignID, contactEmail, expiresAt).Scan(&couponID)
						if err == nil {
							break
						}
						if !isUniqueCouponErr(err) {
							return err
						}
					}
					if err != nil {
						return err
					}
				} else if err != nil {
					return err
				}
			}
			var assignmentID, assignmentStatus string
			err = tx.QueryRow(ctx, `
				INSERT INTO crm_coupon_assignments
					(coupon_id, coupon_campaign_id, lead_id, email_campaign_id, email_log_id, status)
				VALUES ($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,'assigned')
				ON CONFLICT (coupon_id, lead_id) DO UPDATE SET
					email_campaign_id=COALESCE(EXCLUDED.email_campaign_id, crm_coupon_assignments.email_campaign_id),
					email_log_id=COALESCE(EXCLUDED.email_log_id, crm_coupon_assignments.email_log_id),
					updated_at=now()
				RETURNING id::text, status`, couponID, campaignID, leadID, req.EmailCampaignID, req.EmailLogID).
				Scan(&assignmentID, &assignmentStatus)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE crm_coupons SET status='assigned', updated_at=now()
				WHERE id=$1 AND status='active'`, couponID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata)
				SELECT $1,'coupon_assigned','Coupon assigned',$2,$3
				WHERE NOT EXISTS (
					SELECT 1 FROM crm_lead_activities
					WHERE lead_id=$1 AND activity_type='coupon_assigned' AND metadata->>'assignment_id'=$4
				)`, leadID, code, stringMustJSON(map[string]any{"coupon_id": couponID, "coupon_campaign_id": campaignID, "code": code, "assignment_id": assignmentID}), assignmentID); err != nil {
				return err
			}
			out = append(out, generated{CouponID: couponID, Code: code, LeadID: leadID, AssignmentID: assignmentID, Status: assignmentStatus, Created: created})
		}
		return crmAudit(r.Context(), tx, p, "crm.coupons_generated", "crm_coupon_campaign", campaignID, nil,
			map[string]any{"mode": mode, "count": len(out)}, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"coupon_campaign_id": campaignID, "coupons": out}, nil)
}

func (a *API) handleCRMListCoupons(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	q := r.URL.Query()
	where := []string{"1=1"}
	args := []any{}
	add := func(value, column string) {
		if value == "" {
			return
		}
		args = append(args, value)
		where = append(where, column+"=$"+itoa(len(args)))
	}
	if v := strings.TrimSpace(q.Get("coupon_campaign_id")); v != "" {
		args = append(args, v)
		where = append(where, "c.coupon_campaign_id::text=$"+itoa(len(args)))
	}
	if v := strings.TrimSpace(q.Get("lead_id")); v != "" {
		args = append(args, v)
		where = append(where, "c.lead_id::text=$"+itoa(len(args)))
	}
	add(strings.TrimSpace(q.Get("status")), "c.status")
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		args = append(args, "%"+strings.ToLower(v)+"%")
		p := "$" + itoa(len(args))
		where = append(where, "(lower(c.code) LIKE "+p+" OR lower(cc.name) LIKE "+p+")")
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT c.id::text AS id, c.coupon_campaign_id::text AS coupon_campaign_id, cc.name AS coupon_campaign_name,
		       c.code, c.mode, c.lead_id::text AS lead_id, l.lead_number, co.name AS company_name,
		       c.email_campaign_id::text AS email_campaign_id, c.email_log_id::text AS email_log_id,
		       c.assigned_to_email::text AS assigned_to_email, c.expires_at, c.status,
		       c.redemption_count, c.redeemed_count, c.created_at,
		       a.id::text AS assignment_id, a.status AS assignment_status, a.emailed_at, a.clicked_at,
		       a.applied_at, a.redeemed_at
		FROM crm_coupons c
		JOIN crm_coupon_campaigns cc ON cc.id=c.coupon_campaign_id
		LEFT JOIN crm_leads l ON l.id=c.lead_id
		LEFT JOIN crm_companies co ON co.id=l.company_id
		LEFT JOIN crm_coupon_assignments a ON a.coupon_id=c.id AND a.lead_id=c.lead_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY c.created_at DESC LIMIT 500`, args...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handleCRMUpdateCoupon(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	switch req.Status {
	case "active", "revoked", "expired":
	default:
		a.fail(w, r, invalid("status", "INVALID", "Coupon status must be active, revoked or expired."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var before string
		if err := tx.QueryRow(r.Context(), `SELECT status FROM crm_coupons WHERE id=$1 FOR UPDATE`, id).Scan(&before); err != nil {
			return errNotFound
		}
		if _, err := tx.Exec(r.Context(), `UPDATE crm_coupons SET status=$2, updated_at=now() WHERE id=$1`, id, req.Status); err != nil {
			return err
		}
		if req.Status == "revoked" {
			if _, err := tx.Exec(r.Context(), `UPDATE crm_coupon_assignments SET status='revoked', updated_at=now() WHERE coupon_id=$1 AND status NOT IN ('redeemed','applied')`, id); err != nil {
				return err
			}
		}
		return crmAudit(r.Context(), tx, p, "crm.coupon_status_changed", "crm_coupon", id,
			map[string]any{"status": before}, map[string]any{"status": req.Status}, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := queryOneMap(r.Context(), a.pool, `
		SELECT id::text AS id, code, status, coupon_campaign_id::text AS coupon_campaign_id,
		       lead_id::text AS lead_id, expires_at, redemption_count, redeemed_count
		FROM crm_coupons WHERE id=$1`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, row, nil)
}

func (a *API) handleCRMListCouponRedemptions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	q := r.URL.Query()
	where := []string{"1=1"}
	args := []any{}
	if v := strings.TrimSpace(q.Get("coupon_campaign_id")); v != "" {
		args = append(args, v)
		where = append(where, "r.coupon_campaign_id::text=$"+itoa(len(args)))
	}
	if v := strings.TrimSpace(q.Get("lead_id")); v != "" {
		args = append(args, v)
		where = append(where, "r.lead_id::text=$"+itoa(len(args)))
	}
	if v := strings.TrimSpace(q.Get("tenant_id")); v != "" {
		args = append(args, v)
		where = append(where, "r.tenant_id::text=$"+itoa(len(args)))
	}
	if v := strings.TrimSpace(q.Get("redemption_status")); v != "" {
		args = append(args, v)
		where = append(where, "r.redemption_status=$"+itoa(len(args)))
	}
	if v := strings.TrimSpace(q.Get("payment_status")); v != "" {
		args = append(args, v)
		where = append(where, "r.payment_status=$"+itoa(len(args)))
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT r.id::text AS id, r.coupon_id::text AS coupon_id, r.coupon_campaign_id::text AS coupon_campaign_id,
		       cc.name AS coupon_campaign_name, r.coupon_code, r.lead_id::text AS lead_id, l.lead_number,
		       co.name AS company_name, r.tenant_id::text AS tenant_id, t.display_name AS tenant_name,
		       r.user_id::text AS user_id, r.customer_email::text AS customer_email,
		       r.subscription_id::text AS subscription_id, r.subscription_checkout_id::text AS subscription_checkout_id,
		       r.plan_code, r.billing_frequency, r.original_price::float8 AS original_price,
		       r.discount_applied::float8 AS discount_applied, r.final_price::float8 AS final_price,
		       r.trial_extension_days, r.payment_status, r.redemption_status,
		       r.applied_at, r.redeemed_at, r.payment_completed_at, r.created_at
		FROM crm_coupon_redemptions r
		JOIN crm_coupon_campaigns cc ON cc.id=r.coupon_campaign_id
		LEFT JOIN crm_leads l ON l.id=r.lead_id
		LEFT JOIN crm_companies co ON co.id=l.company_id
		LEFT JOIN tenants t ON t.id=r.tenant_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY r.created_at DESC LIMIT 500`, args...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

// handlePublicCRMValidateCoupon validates a CRM coupon and returns server
// calculated pricing. It never accepts discount amounts from the caller.
func (a *API) handlePublicCRMValidateCoupon(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code             string `json:"code"`
		PlanCode         string `json:"plan_code"`
		PlanID           string `json:"plan_id"`
		BillingFrequency string `json:"billing_frequency"`
		Email            string `json:"email"`
		TenantID         string `json:"tenant_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	code := crm.NormalizeCouponCode(req.Code)
	if code == "" {
		a.fail(w, r, invalid("code", "REQUIRED", "Coupon code is required."))
		return
	}
	planCode := strings.TrimSpace(req.PlanCode)
	if planCode == "" && validUUIDOrEmpty(req.PlanID) && req.PlanID != "" {
		_ = a.pool.QueryRow(r.Context(), `SELECT code FROM plans WHERE id=$1`, req.PlanID).Scan(&planCode)
	}
	if req.TenantID != "" && !validUUIDOrEmpty(req.TenantID) {
		a.fail(w, r, invalid("tenant_id", "INVALID", "Tenant id is invalid."))
		return
	}
	v, found, err := a.checkCRMCoupon(r.Context(), a.pool, crmCouponCheckInput{
		Code: code, PlanCode: planCode, BillingFrequency: req.BillingFrequency,
		Email: crm.NormalizeEmail(req.Email), TenantID: strings.TrimSpace(req.TenantID), Now: time.Now(),
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !found || v == nil {
		writeData(w, http.StatusOK, map[string]any{"valid": false, "reason": "COUPON_NOT_FOUND", "coupon_code": code}, nil)
		return
	}
	writeData(w, http.StatusOK, v.toMap(), nil)
}

func (a *API) handleCRMListEngagementWeights(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT factor_key, label, description, weight, enabled, score_type
		FROM crm_scoring_weights WHERE score_type='engagement' ORDER BY weight DESC, factor_key`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handleCRMUpdateEngagementWeights(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		Weights []struct {
			FactorKey string `json:"factor_key"`
			Weight    int    `json:"weight"`
			Enabled   *bool  `json:"enabled"`
		} `json:"weights"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Weights) == 0 {
		a.fail(w, r, invalid("weights", "REQUIRED", "Provide engagement weights to update."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		for _, item := range req.Weights {
			if item.Weight < 0 || item.Weight > 100 {
				return invalid("weight", "INVALID", "Weight must be between 0 and 100.")
			}
			enabled := true
			if item.Enabled != nil {
				enabled = *item.Enabled
			}
			tag, err := tx.Exec(r.Context(), `
				UPDATE crm_scoring_weights SET weight=$2, enabled=$3, updated_by=$4, updated_at=now()
				WHERE factor_key=$1 AND score_type='engagement'`, item.FactorKey, item.Weight, enabled, p.User.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return invalid("factor_key", "UNKNOWN", "Unknown engagement scoring factor.")
			}
		}
		if err := crmAudit(r.Context(), tx, p, "crm.engagement_weights_updated", "crm_scoring_weights", "", nil, req.Weights, ""); err != nil {
			return err
		}
		ids, err := queryMaps(r.Context(), tx, `SELECT id::text AS id FROM crm_leads WHERE merged_into_id IS NULL`)
		if err != nil {
			return err
		}
		for _, row := range ids {
			if _, err := recalculateEngagementScore(r.Context(), tx, asString(row["id"])); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT factor_key, label, description, weight, enabled, score_type
		FROM crm_scoring_weights WHERE score_type='engagement' ORDER BY weight DESC, factor_key`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}
