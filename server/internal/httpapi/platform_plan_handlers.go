package httpapi

import (
	"net/http"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

func (a *API) requirePlatformAdmin(w http.ResponseWriter, r *http.Request, p identity.Principal) bool {
	if !p.PlatformAdmin {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "Platform administrator access is required.")
		return false
	}
	return true
}

func (a *API) handlePlatformListPlans(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name, COALESCE(description,''), status, billing_interval, price::text,
		       currency, trial_days, tax_rate::text, hsn_sac, created_at
		FROM plans ORDER BY price, code`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name, description, status, interval, price, currency, taxRate, hsnSac string
		var trialDays int
		var createdAt interface{}
		if err := rows.Scan(&id, &code, &name, &description, &status, &interval, &price, &currency,
			&trialDays, &taxRate, &hsnSac, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		entRows, err := a.pool.Query(r.Context(), `
			SELECT feature_key, limit_value, enabled, enforcement FROM plan_entitlements
			WHERE plan_id=$1 ORDER BY feature_key`, id)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		entitlements := []map[string]any{}
		for entRows.Next() {
			var feature string
			var limit *int64
			var enabled bool
			var enforcement string
			if err := entRows.Scan(&feature, &limit, &enabled, &enforcement); err != nil {
				entRows.Close()
				a.fail(w, r, err)
				return
			}
			entitlements = append(entitlements, map[string]any{"feature_key": feature,
				"limit_value": limit, "enabled": enabled, "enforcement": enforcement})
		}
		entRows.Close()
		out = append(out, map[string]any{"id": id, "code": code, "name": name, "description": description,
			"status": status, "billing_interval": interval, "price": price, "currency": currency,
			"tax_rate": taxRate, "hsn_sac": hsnSac,
			"trial_days": trialDays, "created_at": createdAt, "entitlements": entitlements})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handlePlatformCreatePlan(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		Code            string `json:"code"`
		Name            string `json:"name"`
		Description     string `json:"description"`
		Price           string `json:"price"`
		Currency        string `json:"currency"`
		TrialDays       int    `json:"trial_days"`
		BillingInterval string `json:"billing_interval"`
		TaxRate         string `json:"tax_rate"`
		HSNCode         string `json:"hsn_sac"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Code = strings.ToLower(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Code == "" || req.Name == "" {
		a.fail(w, r, invalid("code", "REQUIRED", "Plan code and name are required."))
		return
	}
	price := decimal.Zero
	if strings.TrimSpace(req.Price) != "" {
		var err error
		price, err = parseDecimal(req.Price, "price", decimal.Zero, decimal.NewFromInt(10_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if req.TrialDays < 0 || req.TrialDays > 90 {
		a.fail(w, r, invalid("trial_days", "OUT_OF_RANGE", "Trial days must be between 0 and 90."))
		return
	}
	if req.Currency == "" {
		req.Currency = "INR"
	}
	if req.BillingInterval == "" {
		req.BillingInterval = "monthly"
	}
	if req.BillingInterval != "monthly" && req.BillingInterval != "yearly" {
		a.fail(w, r, invalid("billing_interval", "INVALID", "Billing interval must be monthly or yearly."))
		return
	}
	taxRate := decimal.NewFromInt(18)
	if strings.TrimSpace(req.TaxRate) != "" {
		var err error
		taxRate, err = parseDecimal(req.TaxRate, "tax_rate", decimal.Zero, decimal.NewFromInt(100), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if req.HSNCode == "" {
		req.HSNCode = "998314"
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO plans (code, name, description, price, currency, trial_days, billing_interval, tax_rate, hsn_sac)
		VALUES ($1,$2,NULLIF($3,''),$4,$5,$6,$7,$8,$9) RETURNING id`,
		req.Code, req.Name, strings.TrimSpace(req.Description), price.StringFixed(4), req.Currency,
		req.TrialDays, req.BillingInterval, taxRate.StringFixed(2), req.HSNCode).Scan(&id); err != nil {
		if strings.Contains(err.Error(), "23505") {
			a.fail(w, r, invalid("code", "EXISTS", "A plan with this code already exists."))
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id, "code": req.Code}, nil)
}

func (a *API) handlePlatformUpdatePlan(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	var req struct {
		Name            string `json:"name"`
		Description     string `json:"description"`
		Price           string `json:"price"`
		TrialDays       *int   `json:"trial_days"`
		Status          string `json:"status"`
		BillingInterval string `json:"billing_interval"`
		TaxRate         string `json:"tax_rate"`
		HSNCode         string `json:"hsn_sac"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var id, price string
	if err := a.pool.QueryRow(r.Context(), `SELECT id, price::text FROM plans WHERE code=$1`, code).Scan(&id, &price); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if strings.TrimSpace(req.Price) != "" {
		d, err := parseDecimal(req.Price, "price", decimal.Zero, decimal.NewFromInt(10_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		price = d.StringFixed(4)
	}
	if req.Status != "" && req.Status != "active" && req.Status != "inactive" {
		a.fail(w, r, invalid("status", "INVALID", "Status must be active or inactive."))
		return
	}
	if req.BillingInterval != "" && req.BillingInterval != "monthly" && req.BillingInterval != "yearly" {
		a.fail(w, r, invalid("billing_interval", "INVALID", "Billing interval must be monthly or yearly."))
		return
	}
	var taxRate *string
	if strings.TrimSpace(req.TaxRate) != "" {
		d, err := parseDecimal(req.TaxRate, "tax_rate", decimal.Zero, decimal.NewFromInt(100), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		value := d.StringFixed(2)
		taxRate = &value
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE plans SET name=COALESCE(NULLIF($2,''),name),
		       description=CASE WHEN $3='' THEN description ELSE $3 END,
		       price=$4, trial_days=COALESCE($5,trial_days),
		       status=COALESCE(NULLIF($6,''),status),
		       billing_interval=COALESCE(NULLIF($7,''),billing_interval),
		       tax_rate=COALESCE($8::numeric,tax_rate),
		       hsn_sac=COALESCE(NULLIF($9,''),hsn_sac), updated_at=now()
		WHERE id=$1`, id, strings.TrimSpace(req.Name), strings.TrimSpace(req.Description), price,
		req.TrialDays, req.Status, req.BillingInterval, taxRate, req.HSNCode)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}

func (a *API) handlePlatformSetEntitlement(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	feature := strings.TrimSpace(r.PathValue("feature"))
	if code == "" || feature == "" {
		a.fail(w, r, invalid("feature", "REQUIRED", "Plan and feature are required."))
		return
	}
	var req struct {
		LimitValue  *int64 `json:"limit_value"`
		Enabled     *bool  `json:"enabled"`
		Enforcement string `json:"enforcement"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.Enforcement == "" {
		req.Enforcement = "block"
	}
	if req.Enforcement != "block" && req.Enforcement != "warn" && req.Enforcement != "overage" {
		a.fail(w, r, invalid("enforcement", "INVALID", "Enforcement must be block, warn or overage."))
		return
	}
	var planID string
	if err := a.pool.QueryRow(r.Context(), `SELECT id FROM plans WHERE code=$1`, code).Scan(&planID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if req.LimitValue != nil && *req.LimitValue < 0 {
		a.fail(w, r, invalid("limit_value", "INVALID", "Limit must be zero or greater."))
		return
	}
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO plan_entitlements (plan_id, feature_key, limit_value, enabled, enforcement)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (plan_id, feature_key)
		DO UPDATE SET limit_value=EXCLUDED.limit_value, enabled=EXCLUDED.enabled,
		              enforcement=EXCLUDED.enforcement`,
		planID, feature, req.LimitValue, enabled, req.Enforcement); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}
