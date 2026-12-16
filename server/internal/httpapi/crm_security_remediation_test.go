package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func crmWebhookPost(t *testing.T, env *testEnv, provider string, payload []byte, configure func(*http.Request)) (*http.Response, []byte) {
	t.Helper()
	endpoint := env.server.URL + "/api/v1/public/crm/webhooks/email?provider=" + url.QueryEscape(provider)
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		t.Fatalf("new webhook request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if configure != nil {
		configure(req)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("webhook request: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

func crmSignedWebhook(t *testing.T, env *testEnv, provider, payload, secret string, webhookID string) (*http.Response, []byte) {
	t.Helper()
	ts := time.Now().Unix()
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(fmt.Sprintf("%d.%s", ts, payload)))
	sig := hex.EncodeToString(mac.Sum(nil))
	return crmWebhookPost(t, env, provider, []byte(payload), func(req *http.Request) {
		req.Header.Set("X-Sewio-Signature", fmt.Sprintf("t=%d,v1=%s", ts, sig))
		if webhookID != "" {
			req.Header.Set("X-Webhook-Id", webhookID)
		}
	})
}

func crmBasicWebhookProvider(t *testing.T, env *testEnv, provider, payload, user, pass, webhookID string) (*http.Response, []byte) {
	t.Helper()
	return crmWebhookPost(t, env, provider, []byte(payload), func(req *http.Request) {
		req.SetBasicAuth(user, pass)
		if webhookID != "" {
			req.Header.Set("X-Webhook-Id", webhookID)
		}
	})
}

func fetchMetricsBody(t *testing.T, env *testEnv) string {
	t.Helper()
	resp, body := env.do(t, http.MethodGet, "/metrics", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("metrics status = %d", resp.StatusCode)
	}
	return string(body)
}

func countMetricSeries(body, metric string) int {
	count := 0
	prefix := metric + "{"
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, prefix) {
			count++
		}
	}
	return count
}

func metricSeriesValue(body, series string) float64 {
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, series+" ") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				return 0
			}
			v, err := strconv.ParseFloat(fields[len(fields)-1], 64)
			if err != nil {
				return 0
			}
			return v
		}
	}
	return 0
}

func TestCRMWebhookProviderLabelCardinalityBounded(t *testing.T) {
	env, _, _, _ := crmSetup(t)
	before := fetchMetricsBody(t, env)
	beforeSeries := countMetricSeries(before, "sewio_crm_webhook_auth_failures_total")

	const distinctProviders = 1500
	for i := 0; i < distinctProviders; i++ {
		provider := fmt.Sprintf("attacker-provider-%d", i)
		resp, _ := crmBasicWebhookProvider(t, env, provider, `{"events":[]}`, "mailjet", "wrong-secret", "")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("provider %q status = %d, want 401", provider, resp.StatusCode)
		}
	}

	after := fetchMetricsBody(t, env)
	afterSeries := countMetricSeries(after, "sewio_crm_webhook_auth_failures_total")
	if afterSeries > beforeSeries+1 {
		t.Fatalf("auth failure series grew from %d to %d across %d provider values (want <= +1)",
			beforeSeries, afterSeries, distinctProviders)
	}

	// Every auth-failure series must use the fixed allowlist labels.
	allowed := map[string]bool{"mailjet": true, "email": true, "gateway": true, "unknown": true}
	providerLabel := regexp.MustCompile(`provider="([^"]*)"`)
	for _, line := range strings.Split(after, "\n") {
		if !strings.HasPrefix(line, "sewio_crm_webhook_auth_failures_total{") {
			continue
		}
		match := providerLabel.FindStringSubmatch(line)
		if len(match) != 2 {
			t.Fatalf("auth failure metric missing provider label: %s", line)
		}
		if !allowed[match[1]] {
			t.Fatalf("unexpected provider metric label %q in line: %s", match[1], line)
		}
	}
	unknownSeries := `sewio_crm_webhook_auth_failures_total{provider="unknown",reason="invalid_basic_auth"}`
	delta := metricSeriesValue(after, unknownSeries) - metricSeriesValue(before, unknownSeries)
	if delta < distinctProviders {
		t.Fatalf("unknown auth failure delta = %v, want >= %d", delta, distinctProviders)
	}
}

func TestCRMWebhookLongProviderValuesCreateNoNewSeries(t *testing.T) {
	env, _, _, _ := crmSetup(t)
	// Establish the fixed unknown series first.
	resp, _ := crmBasicWebhookProvider(t, env, "unrecognized-provider", `{"events":[]}`, "mailjet", "wrong-secret", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("baseline status = %d, want 401", resp.StatusCode)
	}
	before := fetchMetricsBody(t, env)
	beforeSeries := countMetricSeries(before, "sewio_crm_webhook_auth_failures_total")

	longValue := strings.Repeat("x", 50000)
	for i := 0; i < 5; i++ {
		provider := fmt.Sprintf("%d-%s", i, longValue)
		resp, _ := crmBasicWebhookProvider(t, env, provider, `{"events":[]}`, "mailjet", "wrong-secret", "")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("long provider status = %d, want 401", resp.StatusCode)
		}
	}

	after := fetchMetricsBody(t, env)
	afterSeries := countMetricSeries(after, "sewio_crm_webhook_auth_failures_total")
	if afterSeries != beforeSeries {
		t.Fatalf("long provider values created new series: %d -> %d", beforeSeries, afterSeries)
	}
}

func TestCRMWebhookAuthBehaviorAndApprovedProviderMetrics(t *testing.T) {
	env, _, _, _ := crmSetup(t)
	payload := fmt.Sprintf(`{"events":[{"type":"delivered","event_id":"remediation-%d","message_id":"missing-provider-id","timestamp":%q}]}`,
		time.Now().UnixNano(), time.Now().UTC().Format(time.RFC3339))

	// Wrong Basic auth is rejected and increments the floor metric for mailjet.
	before := fetchMetricsBody(t, env)
	mailjetFailure := `sewio_crm_webhook_auth_failures_total{provider="mailjet",reason="invalid_basic_auth"}`
	resp, _ := crmBasicWebhookProvider(t, env, "mailjet", payload, "mailjet", "wrong-secret", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid basic auth status = %d, want 401", resp.StatusCode)
	}
	after := fetchMetricsBody(t, env)
	if got := metricSeriesValue(after, mailjetFailure) - metricSeriesValue(before, mailjetFailure); got != 1 {
		t.Fatalf("mailjet invalid_basic_auth increment = %v, want 1", got)
	}

	// Wrong gateway HMAC is rejected and increments the fixed gateway metric.
	gatewayFailure := `sewio_crm_webhook_auth_failures_total{provider="gateway",reason="invalid_signature"}`
	before = fetchMetricsBody(t, env)
	resp, _ = crmSignedWebhook(t, env, "gateway", payload, "wrong-secret", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid HMAC status = %d, want 401", resp.StatusCode)
	}
	after = fetchMetricsBody(t, env)
	if got := metricSeriesValue(after, gatewayFailure) - metricSeriesValue(before, gatewayFailure); got != 1 {
		t.Fatalf("gateway invalid_signature increment = %v, want 1", got)
	}

	// Valid Basic Mailjet webhook succeeds and retains provider=mailjet metrics.
	mailjetOK := `sewio_crm_webhook_requests_total{provider="mailjet",result="ok"}`
	mailjetEvents := `sewio_crm_webhook_events_total{provider="mailjet",result="unmatched"}`
	before = fetchMetricsBody(t, env)
	resp, body := crmBasicWebhook(t, env, payload, "mailjet", env.cfg.CRMEmailWebhookSecret, "remediation-mailjet-ok")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid mailjet webhook status = %d, body = %s", resp.StatusCode, body)
	}
	after = fetchMetricsBody(t, env)
	if got := metricSeriesValue(after, mailjetOK) - metricSeriesValue(before, mailjetOK); got != 1 {
		t.Fatalf("mailjet requests_total{result=ok} increment = %v, want 1", got)
	}
	if got := metricSeriesValue(after, mailjetEvents) - metricSeriesValue(before, mailjetEvents); got != 1 {
		t.Fatalf("mailjet events_total{result=unmatched} increment = %v, want 1", got)
	}

	// Valid gateway HMAC webhook succeeds and retains provider=gateway metrics.
	gatewayOK := `sewio_crm_webhook_requests_total{provider="gateway",result="ok"}`
	gatewayEvents := `sewio_crm_webhook_events_total{provider="gateway",result="unmatched"}`
	before = fetchMetricsBody(t, env)
	resp, body = crmSignedWebhook(t, env, "gateway", payload, env.cfg.CRMEmailWebhookSecret, "remediation-gateway-ok")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid gateway webhook status = %d, body = %s", resp.StatusCode, body)
	}
	after = fetchMetricsBody(t, env)
	if got := metricSeriesValue(after, gatewayOK) - metricSeriesValue(before, gatewayOK); got != 1 {
		t.Fatalf("gateway requests_total{result=ok} increment = %v, want 1", got)
	}
	if got := metricSeriesValue(after, gatewayEvents) - metricSeriesValue(before, gatewayEvents); got != 1 {
		t.Fatalf("gateway events_total{result=unmatched} increment = %v, want 1", got)
	}
}
