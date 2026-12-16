package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

type platformCoupon struct {
	ID             string     `json:"id"`
	PlanID         *string    `json:"plan_id,omitempty"`
	PlanCode       *string    `json:"plan_code,omitempty"`
	PlanName       *string    `json:"plan_name,omitempty"`
	Code           string     `json:"code"`
	Description    *string    `json:"description,omitempty"`
	DiscountType   string     `json:"discount_type"`
	DiscountValue  string     `json:"discount_value"`
	MaxRedemptions *int       `json:"max_redemptions,omitempty"`
	RedeemedCount  int        `json:"redeemed_count"`
	StartsAt       *time.Time `json:"starts_at,omitempty"`
	EndsAt         *time.Time `json:"ends_at,omitempty"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"created_at"`
}

const couponSelect = `
	SELECT c.id, c.plan_id, p.code, p.name, c.code, c.description, c.discount_type,
	       c.discount_value::text, c.max_redemptions, c.redeemed_count, c.starts_at,
	       c.ends_at, c.status, c.created_at
	FROM plan_coupons c
	LEFT JOIN plans p ON p.id = c.plan_id`

func scanCoupon(row rowScanner) (platformCoupon, error) {
	var c platformCoupon
	err := row.Scan(&c.ID, &c.PlanID, &c.PlanCode, &c.PlanName, &c.Code, &c.Description,
		&c.DiscountType, &c.DiscountValue, &c.MaxRedemptions, &c.RedeemedCount, &c.StartsAt,
		&c.EndsAt, &c.Status, &c.CreatedAt)
	return c, err
}

func parseCouponTime(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return &parsed, nil
		}
	}
	return nil, invalid("date", "INVALID_DATE", "Use YYYY-MM-DD or an RFC3339 timestamp.")
}

func (a *API) handlePlatformListCoupons(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := a.pool.Query(r.Context(), couponSelect+` ORDER BY c.created_at DESC`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []platformCoupon{}
	for rows.Next() {
		coupon, err := scanCoupon(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, coupon)
	}
	writeData(w, http.StatusOK, out, nil)
}

type couponRequest struct {
	PlanCode       string `json:"plan_code"`
	Code           string `json:"code"`
	Description    string `json:"description"`
	DiscountType   string `json:"discount_type"`
	DiscountValue  string `json:"discount_value"`
	MaxRedemptions *int   `json:"max_redemptions"`
	StartsAt       string `json:"starts_at"`
	EndsAt         string `json:"ends_at"`
	Status         string `json:"status"`
}

func validateCoupon(req *couponRequest) error {
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	if len(req.Code) < 2 || len(req.Code) > 60 {
		return invalid("code", "REQUIRED", "Coupon code must be between 2 and 60 characters.")
	}
	for _, char := range req.Code {
		if !(char >= 'A' && char <= 'Z') && !(char >= '0' && char <= '9') && char != '-' && char != '_' {
			return invalid("code", "INVALID", "Use letters, numbers, hyphens or underscores for the coupon code.")
		}
	}
	if req.DiscountType == "" {
		req.DiscountType = "percent"
	}
	if req.DiscountType != "percent" && req.DiscountType != "fixed" {
		return invalid("discount_type", "INVALID", "Discount type must be percent or fixed.")
	}
	value, err := parseDecimal(req.DiscountValue, "discount_value", decimal.Zero, decimal.NewFromInt(10_000_000), true)
	if err != nil {
		return err
	}
	if req.DiscountType == "percent" && value.GreaterThan(decimal.NewFromInt(100)) {
		return invalid("discount_value", "OUT_OF_RANGE", "A percentage discount cannot exceed 100%.")
	}
	req.DiscountValue = value.StringFixed(4)
	if req.MaxRedemptions != nil && *req.MaxRedemptions < 0 {
		return invalid("max_redemptions", "INVALID", "Maximum redemptions cannot be negative.")
	}
	if req.Status == "" {
		req.Status = "active"
	}
	if req.Status != "active" && req.Status != "inactive" {
		return invalid("status", "INVALID", "Status must be active or inactive.")
	}
	return nil
}

func (a *API) handlePlatformCreateCoupon(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	var req couponRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := validateCoupon(&req); err != nil {
		a.fail(w, r, err)
		return
	}
	var planID *string
	if strings.TrimSpace(req.PlanCode) != "" {
		var id string
		if err := a.pool.QueryRow(r.Context(), `SELECT id FROM plans WHERE code = $1`,
			strings.ToLower(strings.TrimSpace(req.PlanCode))).Scan(&id); err != nil {
			a.fail(w, r, invalid("plan_code", "NOT_FOUND", "Plan was not found."))
			return
		}
		planID = &id
	}
	startsAt, err := parseCouponTime(req.StartsAt)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	endsAt, err := parseCouponTime(req.EndsAt)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if startsAt != nil && endsAt != nil && endsAt.Before(*startsAt) {
		a.fail(w, r, invalid("ends_at", "DATE_ORDER", "End date must not precede the start date."))
		return
	}
	var id string
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO plan_coupons
			(plan_id, code, description, discount_type, discount_value, max_redemptions, starts_at, ends_at, status)
		VALUES (NULLIF($1,'')::uuid,$2,NULLIF($3,''),$4,$5,$6,$7,$8,$9)
		RETURNING id`,
		planID, req.Code, strings.TrimSpace(req.Description), req.DiscountType, req.DiscountValue,
		req.MaxRedemptions, startsAt, endsAt, req.Status).Scan(&id)
	if err != nil {
		if strings.Contains(err.Error(), "plan_coupons_code_uq") || strings.Contains(err.Error(), "23505") {
			a.fail(w, r, invalid("code", "EXISTS", "A coupon with this code already exists."))
			return
		}
		a.fail(w, r, err)
		return
	}
	coupon, err := scanCoupon(a.pool.QueryRow(r.Context(), couponSelect+` WHERE c.id = $1`, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, coupon, nil)
}

func (a *API) handlePlatformUpdateCoupon(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	current, err := scanCoupon(a.pool.QueryRow(r.Context(), couponSelect+` WHERE c.id = $1`, id))
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Description    *string `json:"description"`
		DiscountType   *string `json:"discount_type"`
		DiscountValue  *string `json:"discount_value"`
		MaxRedemptions *int    `json:"max_redemptions"`
		StartsAt       *string `json:"starts_at"`
		EndsAt         *string `json:"ends_at"`
		Status         *string `json:"status"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	update := couponRequest{
		Code:          current.Code,
		DiscountType:  current.DiscountType,
		DiscountValue: current.DiscountValue,
		Status:        current.Status,
	}
	if req.DiscountType != nil {
		update.DiscountType = *req.DiscountType
	}
	if req.DiscountValue != nil {
		update.DiscountValue = *req.DiscountValue
	}
	if req.Status != nil {
		update.Status = *req.Status
	}
	update.MaxRedemptions = current.MaxRedemptions
	if req.MaxRedemptions != nil {
		update.MaxRedemptions = req.MaxRedemptions
	}
	if err := validateCoupon(&update); err != nil {
		a.fail(w, r, err)
		return
	}
	startsAt, endsAt := current.StartsAt, current.EndsAt
	if req.StartsAt != nil {
		startsAt, err = parseCouponTime(*req.StartsAt)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if req.EndsAt != nil {
		endsAt, err = parseCouponTime(*req.EndsAt)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if startsAt != nil && endsAt != nil && endsAt.Before(*startsAt) {
		a.fail(w, r, invalid("ends_at", "DATE_ORDER", "End date must not precede the start date."))
		return
	}
	description := current.Description
	if req.Description != nil {
		trimmed := strings.TrimSpace(*req.Description)
		if trimmed == "" {
			description = nil
		} else {
			description = &trimmed
		}
	}
	if _, err := a.pool.Exec(r.Context(), `
		UPDATE plan_coupons SET description=$2, discount_type=$3, discount_value=$4,
		       max_redemptions=$5, starts_at=$6, ends_at=$7, status=$8, updated_at=now()
		WHERE id=$1`,
		id, description, update.DiscountType, update.DiscountValue, update.MaxRedemptions,
		startsAt, endsAt, update.Status); err != nil {
		a.fail(w, r, err)
		return
	}
	coupon, _ := scanCoupon(a.pool.QueryRow(r.Context(), couponSelect+` WHERE c.id = $1`, id))
	writeData(w, http.StatusOK, coupon, nil)
}

func (a *API) handlePlatformDeleteCoupon(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM plan_coupons WHERE id = $1`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePublicCoupon lets signup/pricing screens validate an active coupon code.
func (a *API) handlePublicCoupon(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(strings.TrimSpace(r.PathValue("code")))
	var coupon platformCoupon
	var value string
	err := a.pool.QueryRow(r.Context(), `
		SELECT c.id, c.plan_id, p.code, p.name, c.code, c.description, c.discount_type,
		       c.discount_value::text, c.max_redemptions, c.redeemed_count, c.starts_at,
		       c.ends_at, c.status, c.created_at
		FROM plan_coupons c LEFT JOIN plans p ON p.id = c.plan_id
		WHERE upper(c.code) = $1 AND c.status = 'active'
		  AND (c.starts_at IS NULL OR c.starts_at <= now())
		  AND (c.ends_at IS NULL OR c.ends_at >= now())
		  AND (c.max_redemptions IS NULL OR c.redeemed_count < c.max_redemptions)`,
		code).Scan(&coupon.ID, &coupon.PlanID, &coupon.PlanCode, &coupon.PlanName, &coupon.Code,
		&coupon.Description, &coupon.DiscountType, &value, &coupon.MaxRedemptions,
		&coupon.RedeemedCount, &coupon.StartsAt, &coupon.EndsAt, &coupon.Status, &coupon.CreatedAt)
	if err != nil {
		// Fall back to the CRM coupon tables so CRM campaign coupon codes also
		// validate through the legacy public coupon endpoint.
		if v, found, checkErr := a.checkCRMCoupon(r.Context(), a.pool, crmCouponCheckInput{Code: code, Now: time.Now()}); checkErr == nil && found && v != nil && v.Valid {
			writeData(w, http.StatusOK, map[string]any{
				"id": v.CouponID, "code": v.CouponCode, "description": v.CouponCampaignName,
				"discount_type": v.DiscountType, "discount_value": v.DiscountValue,
				"discount_label": v.DiscountLabel, "status": "active", "expires_at": v.ExpiresAt,
				"valid": true, "crm_coupon": true,
			}, nil)
			return
		}
		a.fail(w, r, errNotFound)
		return
	}
	coupon.DiscountValue = value
	writeData(w, http.StatusOK, coupon, nil)
}
