package httpapi

import (
	"encoding/json"
	"net/http"
)

type publicPlanEntitlement struct {
	FeatureKey string `json:"feature_key"`
	LimitValue *int64 `json:"limit_value"`
}

type publicPlan struct {
	ID              string                  `json:"id"`
	Code            string                  `json:"code"`
	Name            string                  `json:"name"`
	Description     string                  `json:"description"`
	Price           string                  `json:"price"`
	Currency        string                  `json:"currency"`
	BillingInterval string                  `json:"billing_interval"`
	Entitlements    []publicPlanEntitlement `json:"entitlements"`
}

// handlePublicPlans exposes the active plans, their public prices and plan
// limits to the marketing site. It intentionally omits internal plan metadata.
func (a *API) handlePublicPlans(w http.ResponseWriter, r *http.Request) {
	rows, err := a.pool.Query(r.Context(), `
		SELECT p.id, p.code, p.name, COALESCE(p.description, ''), p.price::text,
		       p.currency, p.billing_interval,
		       COALESCE(json_agg(json_build_object(
		           'feature_key', e.feature_key,
		           'limit_value', e.limit_value
		       ) ORDER BY e.feature_key) FILTER (WHERE e.feature_key IS NOT NULL), '[]'::json)
		FROM plans p
		LEFT JOIN plan_entitlements e ON e.plan_id = p.id AND e.enabled
		WHERE p.status = 'active'
		GROUP BY p.id
		ORDER BY p.price, p.code`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()

	out := []publicPlan{}
	for rows.Next() {
		var plan publicPlan
		var entitlements []byte
		if err := rows.Scan(&plan.ID, &plan.Code, &plan.Name, &plan.Description, &plan.Price,
			&plan.Currency, &plan.BillingInterval, &entitlements); err != nil {
			a.fail(w, r, err)
			return
		}
		if err := json.Unmarshal(entitlements, &plan.Entitlements); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, plan)
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}

	defaultPlanCode, trialDays := "starter", 14
	_ = a.pool.QueryRow(r.Context(), `
		SELECT default_plan_code, trial_days FROM platform_signup_defaults WHERE singleton`).
		Scan(&defaultPlanCode, &trialDays)

	writeData(w, http.StatusOK, out, map[string]any{
		"trial_days":        trialDays,
		"default_plan_code": defaultPlanCode,
	})
}
