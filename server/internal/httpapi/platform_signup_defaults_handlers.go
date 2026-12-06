package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/sewio/sewio/internal/identity"
)

type signupDefaults struct {
	DefaultPlanCode string `json:"default_plan_code"`
	TrialDays       int    `json:"trial_days"`
	UpdatedAt       string `json:"updated_at,omitempty"`
}

func (a *API) handlePlatformGetSignupDefaults(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	var out signupDefaults
	var updated time.Time
	if err := a.pool.QueryRow(r.Context(), `
		SELECT default_plan_code, trial_days, updated_at
		FROM platform_signup_defaults WHERE singleton`).
		Scan(&out.DefaultPlanCode, &out.TrialDays, &updated); err != nil {
		a.fail(w, r, err)
		return
	}
	out.UpdatedAt = updated.UTC().Format(time.RFC3339)
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handlePlatformUpdateSignupDefaults(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		DefaultPlanCode string `json:"default_plan_code"`
		TrialDays       int    `json:"trial_days"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.DefaultPlanCode = strings.ToLower(strings.TrimSpace(req.DefaultPlanCode))
	if req.DefaultPlanCode == "" {
		a.fail(w, r, invalid("default_plan_code", "REQUIRED", "Choose the plan new workspaces should start on."))
		return
	}
	if req.TrialDays < 1 || req.TrialDays > 365 {
		a.fail(w, r, invalid("trial_days", "OUT_OF_RANGE", "Trial days must be between 1 and 365."))
		return
	}
	var planExists bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM plans WHERE code=$1 AND status='active')`,
		req.DefaultPlanCode).Scan(&planExists); err != nil {
		a.fail(w, r, err)
		return
	}
	if !planExists {
		a.fail(w, r, invalid("default_plan_code", "INVALID", "Choose an active plan."))
		return
	}

	var updated time.Time
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO platform_signup_defaults (singleton, default_plan_code, trial_days, updated_at)
		VALUES (TRUE, $1, $2, now())
		ON CONFLICT (singleton) DO UPDATE
		SET default_plan_code=EXCLUDED.default_plan_code,
		    trial_days=EXCLUDED.trial_days,
		    updated_at=now()
		RETURNING updated_at`, req.DefaultPlanCode, req.TrialDays).Scan(&updated); err != nil {
		a.fail(w, r, err)
		return
	}

	writeData(w, http.StatusOK, signupDefaults{
		DefaultPlanCode: req.DefaultPlanCode,
		TrialDays:       req.TrialDays,
		UpdatedAt:       updated.UTC().Format(time.RFC3339),
	}, nil)
}
