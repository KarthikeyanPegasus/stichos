package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestPublicPlansExposePricesAndPlanLimits(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	if _, err := env.pool.Exec(t.Context(), `
		UPDATE platform_signup_defaults SET default_plan_code='starter', trial_days=14 WHERE singleton`); err != nil {
		t.Fatalf("seed starter defaults: %v", err)
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/public/plans", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public plans status = %d, body %s", resp.StatusCode, body)
	}
	payload := string(body)
	for _, want := range []string{
		`"code":"starter"`,
		`"price":"1499`,
		`"currency":"INR"`,
		`"billing_interval":"monthly"`,
		`"feature_key":"users"`,
		`"limit_value":5`,
		`"trial_days":14`,
		`"default_plan_code":"starter"`,
	} {
		if !strings.Contains(payload, want) {
			t.Fatalf("public plans missing %s: %s", want, body)
		}
	}
}
