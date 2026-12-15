package httpapi

import (
	"context"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPlatformSignupDefaultsControlNewTenantPlanAndTrial(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	if _, err := env.pool.Exec(t.Context(), `
		UPDATE platform_signup_defaults SET default_plan_code='starter', trial_days=14 WHERE singleton`); err != nil {
		t.Fatalf("seed starter defaults: %v", err)
	}
	admin := env.register(t, "signup-admin@sewio.test", "SuperSecret123", "Signup Admin", "Signup Admin Works")
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("grant platform admin: %v", err)
	}
	t.Cleanup(func() {
		_, _ = env.pool.Exec(context.Background(), `
			UPDATE platform_signup_defaults
			SET default_plan_code='starter', trial_days=14
			WHERE singleton`)
	})

	member := env.register(t, "signup-member@sewio.test", "SuperSecret123", "Signup Member", "Signup Member Works")
	resp, _ := env.do(t, http.MethodGet, "/api/v1/platform/signup-defaults", member.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin signup defaults = %d, want 403", resp.StatusCode)
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/platform/signup-defaults", admin.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"default_plan_code":"starter"`) ||
		!strings.Contains(string(body), `"trial_days":14`) {
		t.Fatalf("default signup settings: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPut, "/api/v1/platform/signup-defaults", admin.Data.SessionToken, map[string]any{
		"default_plan_code": "growth",
		"trial_days":        21,
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"default_plan_code":"growth"`) ||
		!strings.Contains(string(body), `"trial_days":21`) {
		t.Fatalf("update signup settings: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPut, "/api/v1/platform/signup-defaults", admin.Data.SessionToken, map[string]any{
		"default_plan_code": "missing-plan",
		"trial_days":        21,
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid plan status = %d, body %s", resp.StatusCode, body)
	}

	fresh := env.register(t, "signup-fresh@sewio.test", "SuperSecret123", "Fresh Owner", "Fresh Works")
	var planCode string
	var trialStart, trialEnd time.Time
	if err := env.pool.QueryRow(t.Context(), `
		SELECT p.code, s.trial_start, s.trial_end
		FROM subscriptions s
		JOIN plans p ON p.id = s.plan_id
		WHERE s.tenant_id = $1`, fresh.Data.ActiveTenant.ID).Scan(&planCode, &trialStart, &trialEnd); err != nil {
		t.Fatalf("new tenant subscription: %v", err)
	}
	if planCode != "growth" {
		t.Fatalf("new tenant plan = %q, want growth", planCode)
	}
	days := trialEnd.Sub(trialStart).Hours() / 24
	if math.Abs(days-21) > 0.01 {
		t.Fatalf("new tenant trial days = %.4f, want 21", days)
	}
}
