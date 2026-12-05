package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestTenantUILocalePreference(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "locale@sewio.test", "SuperSecret123", "Locale Owner", "Locale Works")
	token := reg.Data.SessionToken

	for _, locale := range []string{"hi", "ta", "gu", "en"} {
		resp, body := env.do(t, http.MethodPut, "/api/v1/settings/preferences", token,
			map[string]any{"ui.locale": locale})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("set %s: %d %s", locale, resp.StatusCode, body)
		}
	}
	resp, body := env.do(t, http.MethodGet, "/api/v1/settings/preferences", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ui.locale":"en"`) {
		t.Fatalf("get preferences: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/preferences", token,
		map[string]any{"ui.locale": "fr"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "INVALID") {
		t.Fatalf("unsupported locale: %d %s", resp.StatusCode, body)
	}
}
