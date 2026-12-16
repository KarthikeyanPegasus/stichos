package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/crm"
)

func crmBasicWebhook(t *testing.T, env *testEnv, payload, user, pass, webhookID string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, env.server.URL+"/api/v1/public/crm/webhooks/email?provider=mailjet", strings.NewReader(payload))
	if err != nil {
		t.Fatalf("new basic webhook request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(user, pass)
	if webhookID != "" {
		req.Header.Set("X-Webhook-Id", webhookID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("basic webhook request: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

func TestCRMWebhookMailjetBasicAuthBounceUnsubAndReplay(t *testing.T) {
	env, token, _, adminEmail := crmSetup(t)
	var adminID string
	if err := env.pool.QueryRow(t.Context(), `SELECT id::text FROM users WHERE email=$1`, adminEmail).Scan(&adminID); err != nil {
		t.Fatalf("admin id: %v", err)
	}
	ist, _ := time.LoadLocation("Asia/Kolkata")
	realNow := time.Now().In(ist)
	current := time.Date(realNow.Year(), realNow.Month(), realNow.Day()+1, 10, 0, 0, 0, ist)
	lead := createTestLead(t, env, token, map[string]any{
		"company_name": "Webhook Garments", "contact_name": "Webhook Contact",
		"email": "hook@lead.test", "city": "Tiruppur", "assigned_to": adminID,
	})
	leadID := lead["id"].(string)
	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/crm/email-templates", token, map[string]any{
		"key": "audit_webhook_template", "name": "Audit webhook template", "category": "sequence",
		"subject": "Hello {{contact_name}}", "body": "Hello {{contact_name}},\n\nSignup: https://sewio.test/signup\n",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create template: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Audit webhook campaign", "lead_ids": []string{leadID},
		"steps":                 []map[string]any{{"step_no": 1, "day_offset": 0, "template_key": "audit_webhook_template"}},
		"open_tracking_enabled": true, "click_tracking_enabled": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create campaign: %d %s", resp.StatusCode, body)
	}
	campaignID := dataMap(t, body)["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns/"+campaignID+"/activate", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate campaign: %d %s", resp.StatusCode, body)
	}
	sender := &crmFakeSender{}
	worker := crm.NewWorker(env.pool, crm.WithSender(sender), crm.WithBaseURL("http://localhost:5173"), crm.WithNow(func() time.Time { return current }))
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker: %v", err)
	}
	if sender.count() != 1 {
		t.Fatalf("sent emails = %d, want 1", sender.count())
	}
	var logID, providerMessageID string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT id::text, COALESCE(provider_message_id,'') FROM crm_email_logs WHERE campaign_id=$1 AND lead_id=$2`,
		campaignID, leadID).Scan(&logID, &providerMessageID); err != nil {
		t.Fatalf("load email log: %v", err)
	}
	if providerMessageID == "" {
		t.Fatal("provider message id missing")
	}

	// Direct Mailjet-style Basic auth: wrong credentials are rejected.
	nowUnix := time.Now().Unix()
	bouncePayload := fmt.Sprintf(`{"event":"bounce","time":%d,"MessageID":"%s","hard_bounce":true,"error":"550 5.1.1 mailbox unavailable","email":"hook@lead.test"}`,
		nowUnix, providerMessageID)
	resp, body = crmBasicWebhook(t, env, bouncePayload, "mailjet", "wrong-secret", "mailjet-b1")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong basic auth status = %d, want 401: %s", resp.StatusCode, body)
	}
	// Correct Basic auth with Mailjet hard_bounce field is processed as permanent bounce.
	resp, body = crmBasicWebhook(t, env, bouncePayload, "mailjet", env.cfg.CRMEmailWebhookSecret, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"processed":1`) {
		t.Fatalf("basic bounce webhook: %d %s", resp.StatusCode, body)
	}
	var logStatus, deliveryStatus, bounceType, bounceReason string
	var leadBounced bool
	_ = env.pool.QueryRow(t.Context(), `
		SELECT status, delivery_status, COALESCE(bounce_type,''), COALESCE(bounce_reason,'')
		FROM crm_email_logs WHERE id=$1`, logID).Scan(&logStatus, &deliveryStatus, &bounceType, &bounceReason)
	_ = env.pool.QueryRow(t.Context(), `SELECT email_bounced FROM crm_leads WHERE id=$1`, leadID).Scan(&leadBounced)
	if logStatus != "bounced" || deliveryStatus != "bounced" || bounceType != "permanent" || !leadBounced || !strings.Contains(bounceReason, "550") {
		t.Fatalf("mailjet hard bounce mapping wrong: status=%s delivery=%s type=%s bounced=%v reason=%s",
			logStatus, deliveryStatus, bounceType, leadBounced, bounceReason)
	}
	// Retry of the identical body without X-Webhook-Id is deduplicated by body hash,
	// independent of authentication mode/header.
	resp, body = crmBasicWebhook(t, env, bouncePayload, "mailjet", env.cfg.CRMEmailWebhookSecret, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"duplicate":true`) {
		t.Fatalf("basic webhook retry was not deduplicated: %d %s", resp.StatusCode, body)
	}
	var bounceEvents int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_email_events WHERE email_log_id=$1 AND event_type='bounced'`, logID).Scan(&bounceEvents)
	if bounceEvents != 1 {
		t.Fatalf("bounce event count = %d, want 1", bounceEvents)
	}

	// Mailjet unsub event maps to suppression/opt-out instead of being ignored.
	unsubPayload := fmt.Sprintf(`{"event":"unsub","time":%d,"MessageID":"%s","email":"hook@lead.test"}`, nowUnix+1, providerMessageID)
	resp, body = crmBasicWebhook(t, env, unsubPayload, "mailjet", env.cfg.CRMEmailWebhookSecret, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"processed":1`) {
		t.Fatalf("unsub webhook: %d %s", resp.StatusCode, body)
	}
	var optOut bool
	var unsubscribeSuppressions int
	_ = env.pool.QueryRow(t.Context(), `SELECT email_opt_out FROM crm_leads WHERE id=$1`, leadID).Scan(&optOut)
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_suppressions WHERE lead_id=$1 AND reason='unsubscribe'`, leadID).Scan(&unsubscribeSuppressions)
	_ = env.pool.QueryRow(t.Context(), `SELECT status FROM crm_email_logs WHERE id=$1`, logID).Scan(&logStatus)
	if !optOut || unsubscribeSuppressions != 1 || logStatus != "unsubscribed" {
		t.Fatalf("unsub handling wrong: opt_out=%v suppressions=%d log_status=%s", optOut, unsubscribeSuppressions, logStatus)
	}

	// Mailjet soft bounce (hard_bounce=false) maps to temporary.
	softPayload := fmt.Sprintf(`{"event":"bounce","time":%d,"MessageID":"%s","hard_bounce":false,"error":"421 temporary deferral"}`, nowUnix+2, providerMessageID)
	resp, body = crmBasicWebhook(t, env, softPayload, "mailjet", env.cfg.CRMEmailWebhookSecret, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"processed":1`) {
		t.Fatalf("soft bounce webhook: %d %s", resp.StatusCode, body)
	}
	_ = env.pool.QueryRow(t.Context(), `SELECT bounce_type FROM crm_email_logs WHERE id=$1`, logID).Scan(&bounceType)
	if bounceType != "temporary" {
		t.Fatalf("mailjet soft bounce type = %s, want temporary", bounceType)
	}

	// Signed gateway retries with a fresh timestamp/signature but the same body
	// and no X-Webhook-Id must also deduplicate.
	eventTime := time.Now().UTC().Format(time.RFC3339)
	deliveredBody := fmt.Sprintf(`{"events":[{"type":"delivered","message_id":"%s","timestamp":"%s"}]}`, providerMessageID, eventTime)
	resp, body = crmWebhook(t, env, deliveredBody, time.Now().Unix(), "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"processed":1`) {
		t.Fatalf("signed delivered webhook: %d %s", resp.StatusCode, body)
	}
	resp, body = crmWebhook(t, env, deliveredBody, time.Now().Unix()+1, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"duplicate":true`) {
		t.Fatalf("signed webhook re-sign retry was not deduplicated: %d %s", resp.StatusCode, body)
	}
	var deliveredEvents int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_email_events WHERE email_log_id=$1 AND event_type='delivered'`, logID).Scan(&deliveredEvents)
	if deliveredEvents != 1 {
		t.Fatalf("delivered event count = %d, want 1", deliveredEvents)
	}
}
