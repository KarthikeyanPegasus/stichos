package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestTenantDomainSenderIdentityAndResolution(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "domains@sewio.test", "SuperSecret123", "Domain Owner", "Domain Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID

	resp, body := env.do(t, http.MethodPost, "/api/v1/settings/domains", token, map[string]any{
		"domain": "https://shop.example.test/", "purpose": "storefront",
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), "_sewio.shop.example.test") {
		t.Fatalf("create domain: %d %s", resp.StatusCode, body)
	}
	var created struct {
		Data struct {
			ID            string `json:"id"`
			ExpectedValue string `json:"expected_value"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	domainID := created.Data.ID
	expected := created.Data.ExpectedValue

	originalLookup := lookupTXT
	defer func() { lookupTXT = originalLookup }()
	lookupTXT = func(name string) ([]string, error) { return nil, nil }
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/domains/"+domainID+"/verify", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"failed"`) {
		t.Fatalf("failed verify: %d %s", resp.StatusCode, body)
	}
	lookupTXT = func(name string) ([]string, error) {
		if name != "_sewio.shop.example.test" {
			t.Fatalf("unexpected TXT lookup %s", name)
		}
		return []string{"v=spf1", expected}, nil
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/domains/"+domainID+"/verify", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"verified"`) {
		t.Fatalf("verify domain: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/resolve-domain?domain=shop.example.test", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"tenant_id":"`+tenantID+`"`) ||
		!strings.Contains(string(body), `"purpose":"storefront"`) {
		t.Fatalf("resolve domain: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/sender-identity", token, map[string]any{
		"from_name": "Domain Works Billing", "from_email": "billing@shop.example.test",
		"reply_to": "support@shop.example.test",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "_sewio-sender.shop.example.test") {
		t.Fatalf("save sender: %d %s", resp.StatusCode, body)
	}
	var senderOut struct {
		Data struct {
			ExpectedValue string `json:"expected_value"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &senderOut); err != nil {
		t.Fatal(err)
	}
	lookupTXT = func(name string) ([]string, error) {
		if name != "_sewio-sender.shop.example.test" {
			t.Fatalf("unexpected sender TXT lookup %s", name)
		}
		return []string{senderOut.Data.ExpectedValue}, nil
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/sender-identity/verify", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"verified"`) {
		t.Fatalf("verify sender: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/sender-identity", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"verified"`) ||
		!strings.Contains(string(body), "billing@shop.example.test") {
		t.Fatalf("sender detail: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/domains", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"verified"`) ||
		!strings.Contains(string(body), `"ssl_status":"active"`) {
		t.Fatalf("domain list: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/settings/domains/"+domainID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete domain: %d", resp.StatusCode)
	}
}
