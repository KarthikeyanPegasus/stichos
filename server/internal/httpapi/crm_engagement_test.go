package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/crm"
)

func crmWebhook(t *testing.T, env *testEnv, payload string, timestamp int64, webhookID string) (*http.Response, []byte) {
	t.Helper()
	return crmWebhookWithSecret(t, env, payload, timestamp, webhookID, env.cfg.CRMEmailWebhookSecret)
}

func crmWebhookWithSecret(t *testing.T, env *testEnv, payload string, timestamp int64, webhookID, secret string) (*http.Response, []byte) {
	t.Helper()
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(fmt.Sprintf("%d.%s", timestamp, payload)))
	signature := hex.EncodeToString(mac.Sum(nil))
	req, err := http.NewRequest(http.MethodPost, env.server.URL+"/api/v1/public/crm/webhooks/email?provider=test", strings.NewReader(payload))
	if err != nil {
		t.Fatalf("new webhook request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Sewio-Signature", fmt.Sprintf("t=%d,v1=%s", timestamp, signature))
	if webhookID != "" {
		req.Header.Set("X-Webhook-Id", webhookID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("webhook request: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

func crmGetNoRedirect(t *testing.T, env *testEnv, path, userAgent string) (*http.Response, []byte) {
	t.Helper()
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest(http.MethodGet, env.server.URL+path, nil)
	if err != nil {
		t.Fatalf("new tracking request: %v", err)
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("tracking request: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

func boolIs(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func TestCRMEmailEngagementTrackingAndWebhook(t *testing.T) {
	env, token, _, adminEmail := crmSetup(t)
	var adminID string
	if err := env.pool.QueryRow(t.Context(), `SELECT id::text FROM users WHERE email='crm-admin@sewio.test'`).Scan(&adminID); err != nil {
		t.Fatalf("admin id: %v", err)
	}
	ist, _ := time.LoadLocation("Asia/Kolkata")
	realNow := time.Now().In(ist)
	current := time.Date(realNow.Year(), realNow.Month(), realNow.Day()+1, 10, 0, 0, 0, ist)

	lead := createTestLead(t, env, token, map[string]any{
		"company_name": "Tracking Garments", "contact_name": "Track Contact",
		"email": "track@lead.test", "city": "Tiruppur", "assigned_to": adminID,
	})
	leadID := lead["id"].(string)

	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/crm/email-templates", token, map[string]any{
		"key": "tracked_intro", "name": "Tracked intro", "category": "sequence",
		"subject": "Hello {{contact_name}}",
		"body":    "Hello {{contact_name}},\n\nPricing: https://sewio.test/pricing\nSignup: https://sewio.test/signup\nDemo: https://sewio.test/demo\n",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create tracked template: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Tracking campaign", "lead_ids": []string{leadID},
		"steps":                 []map[string]any{{"step_no": 1, "day_offset": 0, "template_key": "tracked_intro"}},
		"open_tracking_enabled": true, "click_tracking_enabled": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create tracking campaign: %d %s", resp.StatusCode, body)
	}
	campaignID := dataMap(t, body)["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns/"+campaignID+"/activate", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate tracking campaign: %d %s", resp.StatusCode, body)
	}
	sender := &crmFakeSender{}
	worker := crm.NewWorker(env.pool, crm.WithSender(sender), crm.WithBaseURL("http://localhost:5173"),
		crm.WithNow(func() time.Time { return current }))
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker send: %v", err)
	}
	if sender.count() != 1 {
		t.Fatalf("sent %d emails, want 1", sender.count())
	}
	msg := sender.msgs[0]
	if !strings.Contains(msg.HTMLBody, "/api/v1/public/crm/track/open/") ||
		!strings.Contains(msg.HTMLBody, "/api/v1/public/crm/track/click/") {
		t.Fatalf("email missing tracking pixel/links: html=%s", msg.HTMLBody)
	}
	if !strings.Contains(msg.Body, "/api/v1/public/crm/track/click/") || strings.Contains(msg.Body, "Pricing: https://sewio.test/pricing") {
		t.Fatalf("plain-text body links were not rewritten for click tracking: %s", msg.Body)
	}
	var logID, providerMessageID, trackingToken, deliveryStatus string
	var deliveredAt, firstOpenedAt *time.Time
	if err := env.pool.QueryRow(t.Context(), `
		SELECT id::text, COALESCE(provider_message_id,''), COALESCE(tracking_token,''), delivery_status, delivered_at, first_opened_at
		FROM crm_email_logs WHERE campaign_id=$1 AND lead_id=$2`, campaignID, leadID).
		Scan(&logID, &providerMessageID, &trackingToken, &deliveryStatus, &deliveredAt, &firstOpenedAt); err != nil {
		t.Fatalf("load email log: %v", err)
	}
	if deliveryStatus != "accepted" || deliveredAt != nil || firstOpenedAt != nil || trackingToken == "" {
		t.Fatalf("fresh sent email state wrong: status=%s delivered_at=%v token=%q", deliveryStatus, deliveredAt, trackingToken)
	}
	if providerMessageID == "" {
		t.Fatal("provider message id not recorded")
	}

	// Webhook signature verification and replay protection.
	eventTime := time.Now().UTC().Format(time.RFC3339)
	payload := fmt.Sprintf(`{"events":[{"type":"delivered","message_id":"%s","response":"250 OK","timestamp":"%s"}]}`, providerMessageID, eventTime)
	resp, _ = crmWebhookWithSecret(t, env, payload, time.Now().Unix(), "delivery-1", "wrong-secret")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad webhook signature status = %d, want 401", resp.StatusCode)
	}
	resp, _ = crmWebhook(t, env, payload, time.Now().Add(-10*time.Minute).Unix(), "delivery-1")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("stale webhook timestamp status = %d, want 401", resp.StatusCode)
	}
	resp, body = crmWebhook(t, env, payload, time.Now().Unix(), "delivery-1")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"processed":1`) {
		t.Fatalf("delivery webhook: %d %s", resp.StatusCode, body)
	}
	// Same signed payload replayed is ignored.
	resp, body = crmWebhook(t, env, payload, time.Now().Unix(), "delivery-1")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"duplicate":true`) {
		t.Fatalf("replayed webhook should be duplicate: %d %s", resp.StatusCode, body)
	}
	var eventCount, activityCount int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_email_events WHERE email_log_id=$1 AND event_type='delivered'`, logID).Scan(&eventCount)
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_lead_activities WHERE lead_id=$1 AND activity_type='email_delivered'`, leadID).Scan(&activityCount)
	if eventCount != 1 || activityCount != 1 {
		t.Fatalf("delivery events=%d activities=%d, want 1 each", eventCount, activityCount)
	}
	_ = env.pool.QueryRow(t.Context(), `SELECT delivery_status, delivered_at FROM crm_email_logs WHERE id=$1`, logID).Scan(&deliveryStatus, &deliveredAt)
	if deliveryStatus != "delivered" || deliveredAt == nil {
		t.Fatalf("delivery status = %s delivered_at=%v", deliveryStatus, deliveredAt)
	}
	var fitScore, engagementScore int
	_ = env.pool.QueryRow(t.Context(), `SELECT current_lead_score, engagement_score FROM crm_leads WHERE id=$1`, leadID).Scan(&fitScore, &engagementScore)
	if engagementScore != 5 || fitScore != 0 {
		t.Fatalf("engagement=%d fit=%d, want engagement 5 and fit 0 after delivery", engagementScore, fitScore)
	}

	// Open tracking pixel: repeated opens count as total opens but one unique open.
	chromeUA := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120 Safari/537.36"
	for i := 0; i < 2; i++ {
		resp, pixel := crmGetNoRedirect(t, env, "/api/v1/public/crm/track/open/"+trackingToken+".gif", chromeUA)
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/gif") || len(pixel) == 0 {
			t.Fatalf("open pixel response wrong: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}
	resp, _ = crmGetNoRedirect(t, env, "/api/v1/public/crm/track/open/"+trackingToken+".gif", "Mozilla/5.0 (compatible; GoogleImageProxy)")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("proxy open pixel status = %d", resp.StatusCode)
	}
	var totalOpens, uniqueOpens, automatedOpens int
	_ = env.pool.QueryRow(t.Context(), `
		SELECT count(*), count(DISTINCT email_log_id),
		       count(*) FILTER (WHERE is_suspected_automated)
		FROM crm_email_events WHERE email_log_id=$1 AND event_type='opened'`, logID).
		Scan(&totalOpens, &uniqueOpens, &automatedOpens)
	if totalOpens != 3 || uniqueOpens != 1 || automatedOpens != 1 {
		t.Fatalf("open metrics total=%d unique=%d automated=%d, want 3/1/1", totalOpens, uniqueOpens, automatedOpens)
	}
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_lead_activities WHERE lead_id=$1 AND activity_type='email_opened'`, leadID).Scan(&activityCount)
	if activityCount != 1 {
		t.Fatalf("email_opened timeline activity count = %d, want 1", activityCount)
	}
	_ = env.pool.QueryRow(t.Context(), `SELECT engagement_score FROM crm_leads WHERE id=$1`, leadID).Scan(&engagementScore)
	if engagementScore != 8 {
		t.Fatalf("engagement score after human open = %d, want 8", engagementScore)
	}

	// Click tracking redirect for signup, pricing and demo links.
	tokenFor := func(fragment string) string {
		var tk string
		if err := env.pool.QueryRow(t.Context(), `
			SELECT token FROM crm_email_tracking_links
			WHERE email_log_id=$1 AND original_url LIKE $2 ORDER BY created_at LIMIT 1`, logID, "%"+fragment+"%").Scan(&tk); err != nil {
			t.Fatalf("tracking link for %s: %v", fragment, err)
		}
		return tk
	}
	signupToken := tokenFor("/signup")
	resp, _ = crmGetNoRedirect(t, env, "/api/v1/public/crm/track/click/"+signupToken, chromeUA)
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("click redirect status = %d, want 302", resp.StatusCode)
	}
	location := resp.Header.Get("Location")
	if !strings.HasPrefix(location, "https://sewio.test/signup") || !strings.Contains(location, "satt=") {
		t.Fatalf("click redirect location wrong: %s", location)
	}
	if strings.Contains(location, leadID) || strings.Contains(location, "track@lead.test") || strings.Contains(location, logID) {
		t.Fatalf("tracking URL leaked sensitive identifiers: %s", location)
	}
	if !strings.Contains(strings.Join(resp.Header.Values("Set-Cookie"), ";"), "sewio_satt=") {
		t.Fatal("click redirect did not set satt cookie")
	}
	resp, _ = crmGetNoRedirect(t, env, "/api/v1/public/crm/track/click/"+signupToken, chromeUA)
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("second click status = %d", resp.StatusCode)
	}
	var totalClicks, uniqueClicks, clickRows, signupVisited int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_email_events WHERE email_log_id=$1 AND event_type='clicked'`, logID).Scan(&totalClicks)
	_ = env.pool.QueryRow(t.Context(), `SELECT count(DISTINCT email_log_id) FROM crm_email_events WHERE email_log_id=$1 AND event_type='clicked'`, logID).Scan(&uniqueClicks)
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_email_clicks WHERE email_log_id=$1`, logID).Scan(&clickRows)
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_email_events WHERE email_log_id=$1 AND event_type='signup_page_visited'`, logID).Scan(&signupVisited)
	if totalClicks != 2 || uniqueClicks != 1 || clickRows != 2 || signupVisited != 2 {
		t.Fatalf("click metrics total=%d unique=%d rows=%d signupVisited=%d", totalClicks, uniqueClicks, clickRows, signupVisited)
	}
	_ = env.pool.QueryRow(t.Context(), `SELECT engagement_score FROM crm_leads WHERE id=$1`, leadID).Scan(&engagementScore)
	if engagementScore != 20 {
		t.Fatalf("engagement score after signup click = %d, want 20", engagementScore)
	}

	// Pricing click creates a sales follow-up task.
	resp, _ = crmGetNoRedirect(t, env, "/api/v1/public/crm/track/click/"+tokenFor("/pricing"), chromeUA)
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("pricing click status = %d", resp.StatusCode)
	}
	var pricingTaskCount int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM crm_follow_up_tasks WHERE lead_id=$1 AND title='Follow up: pricing link clicked'`, leadID).Scan(&pricingTaskCount); err != nil || pricingTaskCount != 1 {
		t.Fatalf("pricing click follow-up tasks = %d (err=%v), want 1", pricingTaskCount, err)
	}
	_ = env.pool.QueryRow(t.Context(), `SELECT engagement_score FROM crm_leads WHERE id=$1`, leadID).Scan(&engagementScore)
	if engagementScore < 40 {
		t.Fatalf("engagement score after pricing click = %d, want at least 40", engagementScore)
	}

	// Demo click queues a notification for the assigned sales representative.
	resp, _ = crmGetNoRedirect(t, env, "/api/v1/public/crm/track/click/"+tokenFor("/demo"), chromeUA)
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("demo click status = %d", resp.StatusCode)
	}
	var notificationCount int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM crm_internal_notifications WHERE lead_id=$1 AND kind='demo_click'`, leadID).Scan(&notificationCount); err != nil || notificationCount != 1 {
		t.Fatalf("demo click notifications = %d (err=%v), want 1", notificationCount, err)
	}
	beforeNotify := sender.count()
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker notification flush: %v", err)
	}
	notified := false
	for _, sent := range sender.msgs[beforeNotify:] {
		if sent.To == adminEmail && strings.Contains(sent.Subject, "Demo link clicked") {
			notified = true
		}
	}
	if !notified {
		t.Fatalf("assigned rep notification email not sent to %s", adminEmail)
	}
	var notificationStatus string
	_ = env.pool.QueryRow(t.Context(), `SELECT status FROM crm_internal_notifications WHERE lead_id=$1 AND kind='demo_click'`, leadID).Scan(&notificationStatus)
	if notificationStatus != "sent" {
		t.Fatalf("notification status = %s, want sent", notificationStatus)
	}

	// Deferred then bounced webhook events on a second lead.
	lead2 := createTestLead(t, env, token, map[string]any{
		"company_name": "Bounce Garments", "contact_name": "Bounce", "email": "bounce@lead.test", "city": "Erode",
	})
	lead2ID := lead2["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Bounce campaign", "lead_ids": []string{lead2ID},
		"steps": []map[string]any{{"step_no": 1, "day_offset": 0, "template_key": "introduction"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create bounce campaign: %d %s", resp.StatusCode, body)
	}
	bounceCampaign := dataMap(t, body)["id"].(string)
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns/"+bounceCampaign+"/activate", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate bounce campaign = %d", resp.StatusCode)
	}
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker bounce send: %v", err)
	}
	var log2ID, providerID2 string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT id::text, provider_message_id FROM crm_email_logs
		WHERE campaign_id=$1 AND lead_id=$2 ORDER BY created_at DESC LIMIT 1`, bounceCampaign, lead2ID).Scan(&log2ID, &providerID2); err != nil {
		t.Fatalf("bounce email log: %v", err)
	}
	resp, body = crmWebhook(t, env, fmt.Sprintf(`{"type":"deferred","message_id":"%s","reason":"4.7.1 temporary deferral","timestamp":"%s"}`, providerID2, eventTime), time.Now().Unix(), "deferred-1")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("deferred webhook: %d %s", resp.StatusCode, body)
	}
	var log2Status string
	var lead2Bounced bool
	_ = env.pool.QueryRow(t.Context(), `SELECT delivery_status FROM crm_email_logs WHERE id=$1`, log2ID).Scan(&log2Status)
	_ = env.pool.QueryRow(t.Context(), `SELECT email_bounced FROM crm_leads WHERE id=$1`, lead2ID).Scan(&lead2Bounced)
	if log2Status != "deferred" || lead2Bounced {
		t.Fatalf("temporary deferral handling wrong: status=%s bounced=%v", log2Status, lead2Bounced)
	}
	resp, body = crmWebhook(t, env, fmt.Sprintf(`{"type":"bounced","message_id":"%s","reason":"5.1.1 mailbox unavailable","bounce_type":"permanent","timestamp":"%s"}`, providerID2, eventTime), time.Now().Unix(), "bounce-1")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bounced webhook: %d %s", resp.StatusCode, body)
	}
	var bounceType, bounceReason string
	_ = env.pool.QueryRow(t.Context(), `SELECT delivery_status, COALESCE(bounce_type,''), COALESCE(bounce_reason,'') FROM crm_email_logs WHERE id=$1`, log2ID).Scan(&log2Status, &bounceType, &bounceReason)
	_ = env.pool.QueryRow(t.Context(), `SELECT email_bounced FROM crm_leads WHERE id=$1`, lead2ID).Scan(&lead2Bounced)
	var suppressionCount int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_suppressions WHERE lead_id=$1 AND reason='bounce'`, lead2ID).Scan(&suppressionCount)
	if log2Status != "bounced" || bounceType != "permanent" || !lead2Bounced || suppressionCount != 1 {
		t.Fatalf("bounce handling wrong: status=%s type=%s bounced=%v suppressions=%d reason=%s", log2Status, bounceType, lead2Bounced, suppressionCount, bounceReason)
	}

	// Delivered but no measurable engagement after N days creates one follow-up task.
	lead3 := createTestLead(t, env, token, map[string]any{
		"company_name": "Quiet Garments", "contact_name": "Quiet", "email": "quiet@lead.test", "city": "Salem",
	})
	lead3ID := lead3["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Quiet campaign", "lead_ids": []string{lead3ID},
		"steps": []map[string]any{{"step_no": 1, "day_offset": 0, "template_key": "introduction"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create quiet campaign: %d %s", resp.StatusCode, body)
	}
	quietCampaign := dataMap(t, body)["id"].(string)
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns/"+quietCampaign+"/activate", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate quiet campaign = %d", resp.StatusCode)
	}
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker quiet send: %v", err)
	}
	var log3ID, providerID3 string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT id::text, provider_message_id FROM crm_email_logs
		WHERE campaign_id=$1 AND lead_id=$2 ORDER BY created_at DESC LIMIT 1`, quietCampaign, lead3ID).Scan(&log3ID, &providerID3); err != nil {
		t.Fatalf("quiet email log: %v", err)
	}
	oldDelivered := current.AddDate(0, 0, -4).UTC().Format(time.RFC3339)
	resp, body = crmWebhook(t, env, fmt.Sprintf(`{"type":"delivered","message_id":"%s","timestamp":"%s"}`, providerID3, oldDelivered), time.Now().Unix(), "quiet-delivery-1")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("quiet delivered webhook: %d %s", resp.StatusCode, body)
	}
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker no-engagement automation: %v", err)
	}
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker no-engagement automation repeat: %v", err)
	}
	var noEngagementTasks int
	_ = env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM crm_follow_up_tasks
		WHERE lead_id=$1 AND title='Follow up: no measurable engagement after email'`, lead3ID).Scan(&noEngagementTasks)
	if noEngagementTasks != 1 {
		t.Fatalf("no-engagement follow-up tasks = %d, want 1 (deduped)", noEngagementTasks)
	}
}

func TestCRMCouponsSignupAttributionAndCampaignAnalytics(t *testing.T) {
	env, token, _, adminEmail := crmSetup(t)
	_ = adminEmail
	ist, _ := time.LoadLocation("Asia/Kolkata")
	realNow := time.Now().In(ist)
	current := time.Date(realNow.Year(), realNow.Month(), realNow.Day()+1, 10, 0, 0, 0, ist)
	expires := time.Now().AddDate(0, 1, 0).Format("2006-01-02")
	starts := time.Now().AddDate(0, 0, -1).Format("2006-01-02")

	// Coupon campaign CRUD: shared + unique modes.
	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/crm/coupon-campaigns", token, map[string]any{
		"name": "Launch 20", "description": "Shared launch discount", "mode": "shared", "shared_code": "SEWIO20",
		"discount_type": "percentage", "discount_value": "20",
		"applicable_plans": []string{"starter", "enterprise"}, "applicable_billing_frequencies": []string{"monthly"},
		"starts_at": starts, "expires_at": expires, "max_redemptions": 1, "max_redemptions_per_customer": 1,
		"new_customers_eligible": true, "existing_customers_eligible": true, "discount_duration": "one_time", "status": "active",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create shared coupon campaign: %d %s", resp.StatusCode, body)
	}
	sharedCampaign := dataMap(t, body)
	if sharedCampaign["shared_coupon_code"] != "SEWIO20" || sharedCampaign["status"] != "active" {
		t.Fatalf("shared coupon campaign wrong: %s", body)
	}
	sharedID := sharedCampaign["id"].(string)

	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/coupon-campaigns", token, map[string]any{
		"name": "Unique 25", "mode": "unique", "code_prefix": "SEWIO",
		"discount_type": "percentage", "discount_value": "25",
		"applicable_plans": []string{"starter", "enterprise"}, "applicable_billing_frequencies": []string{"monthly"},
		"starts_at": starts, "expires_at": expires, "max_redemptions": 5, "max_redemptions_per_customer": 1,
		"new_customers_eligible": true, "existing_customers_eligible": true, "discount_duration": "one_time", "status": "active",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create unique coupon campaign: %d %s", resp.StatusCode, body)
	}
	uniqueCampaignID := dataMap(t, body)["id"].(string)

	// Public validation: server-calculated pricing and plan eligibility.
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/crm/coupons/validate", "", map[string]any{
		"code": "sewio20", "plan_code": "starter",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("validate shared coupon: %d %s", resp.StatusCode, body)
	}
	validated := dataMap(t, body)
	if validated["valid"] != true || validated["discount"] != "299.80" || validated["final_price"] != "1199.20" {
		t.Fatalf("shared coupon pricing wrong: %s", body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/crm/coupons/validate", "", map[string]any{
		"code": "SEWIO20", "plan_code": "growth",
	})
	if resp.StatusCode != http.StatusOK || dataMap(t, body)["valid"] != false || dataMap(t, body)["reason"] != "PLAN_NOT_ELIGIBLE" {
		t.Fatalf("plan eligibility check failed: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/crm/coupons/validate", "", map[string]any{
		"code": "NOPE404", "plan_code": "starter",
	})
	if resp.StatusCode != http.StatusOK || dataMap(t, body)["reason"] != "COUPON_NOT_FOUND" {
		t.Fatalf("missing coupon validation wrong: %d %s", resp.StatusCode, body)
	}

	// Lead + unique coupon generation.
	lead := createTestLead(t, env, token, map[string]any{
		"company_name": "Attribution Garments", "contact_name": "Attribution Owner",
		"email": "attribution@lead.test", "city": "Tiruppur", "business_category": "Garment Manufacturer",
	})
	leadID := lead["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/coupon-campaigns/"+uniqueCampaignID+"/generate", token, map[string]any{
		"lead_ids": []string{leadID},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("generate unique coupon: %d %s", resp.StatusCode, body)
	}
	generated := dataMap(t, body)["coupons"].([]any)
	if len(generated) != 1 {
		t.Fatalf("generated coupons = %d, want 1", len(generated))
	}
	gen := generated[0].(map[string]any)
	couponCode := gen["code"].(string)
	if !strings.HasPrefix(couponCode, "SEWIO-") || len(couponCode) != len("SEWIO-")+5 || gen["created"] != true {
		t.Fatalf("unique coupon code format wrong: %v", gen)
	}

	// Coupon variables in template preview and activation validation.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/email-templates", token, map[string]any{
		"key": "coupon_offer", "name": "Coupon offer", "category": "offer",
		"subject": "A special offer for {{company_name}}",
		"body":    "Hello {{contact_name}},\n\nCoupon: {{coupon_code}}\nDiscount: {{coupon_discount}}\nValid until: {{coupon_expiry}}\nCampaign: {{coupon_campaign}}\nRedeem: {{coupon_redemption_url}}\nSignup: https://sewio.test/signup",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create coupon template: %d %s", resp.StatusCode, body)
	}
	offerTemplateID := dataMap(t, body)["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/email-templates/"+offerTemplateID+"/preview", token, map[string]any{
		"lead_id": leadID, "coupon_campaign_id": uniqueCampaignID,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview coupon template: %d %s", resp.StatusCode, body)
	}
	preview := dataMap(t, body)
	if !strings.Contains(preview["body"].(string), couponCode) || !strings.Contains(preview["body"].(string), "25% off") {
		t.Fatalf("coupon template preview missing dynamic coupon variables: %s", body)
	}

	// A draft coupon campaign cannot back an active email campaign.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/coupon-campaigns", token, map[string]any{
		"name": "Draft coupons", "mode": "unique", "code_prefix": "DRAFT",
		"discount_type": "fixed", "discount_value": "100", "status": "draft", "expires_at": expires,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create draft coupon campaign: %d %s", resp.StatusCode, body)
	}
	draftCouponCampaignID := dataMap(t, body)["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Draft coupon campaign", "lead_ids": []string{leadID},
		"steps":              []map[string]any{{"step_no": 1, "day_offset": 0, "template_key": "coupon_offer"}},
		"coupon_campaign_id": draftCouponCampaignID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create draft coupon email campaign: %d %s", resp.StatusCode, body)
	}
	draftEmailCampaignID := dataMap(t, body)["id"].(string)
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns/"+draftEmailCampaignID+"/activate", token, map[string]any{})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("activating campaign with draft coupon campaign = %d, want 422", resp.StatusCode)
	}

	// Active campaign linked to the unique coupon campaign.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Attribution campaign", "lead_ids": []string{leadID},
		"steps":              []map[string]any{{"step_no": 1, "day_offset": 0, "template_key": "coupon_offer"}},
		"coupon_campaign_id": uniqueCampaignID, "open_tracking_enabled": true, "click_tracking_enabled": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create attribution campaign: %d %s", resp.StatusCode, body)
	}
	campaignID := dataMap(t, body)["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns/"+campaignID+"/activate", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate attribution campaign: %d %s", resp.StatusCode, body)
	}
	sender := &crmFakeSender{}
	worker := crm.NewWorker(env.pool, crm.WithSender(sender), crm.WithBaseURL("http://localhost:5173"),
		crm.WithNow(func() time.Time { return current }))
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker send coupon email: %v", err)
	}
	if sender.count() != 1 {
		t.Fatalf("coupon campaign sent %d emails, want 1", sender.count())
	}
	if !strings.Contains(sender.msgs[0].Body, couponCode) || !strings.Contains(sender.msgs[0].Body, "25% off") {
		t.Fatalf("sent coupon email missing coupon details: %s", sender.msgs[0].Body)
	}
	var logID, providerID string
	_ = env.pool.QueryRow(t.Context(), `
		SELECT id::text, provider_message_id FROM crm_email_logs WHERE campaign_id=$1 AND lead_id=$2`, campaignID, leadID).
		Scan(&logID, &providerID)
	var assignmentStatus, couponStatus string
	var emailedAt *time.Time
	if err := env.pool.QueryRow(t.Context(), `
		SELECT a.status, c.status, a.emailed_at FROM crm_coupon_assignments a
		JOIN crm_coupons c ON c.id=a.coupon_id WHERE a.lead_id=$1 ORDER BY a.assigned_at DESC LIMIT 1`, leadID).
		Scan(&assignmentStatus, &couponStatus, &emailedAt); err != nil {
		t.Fatalf("coupon assignment state: %v", err)
	}
	if assignmentStatus != "emailed" || couponStatus != "emailed" || emailedAt == nil {
		t.Fatalf("coupon assignment/delivery state wrong: assignment=%s coupon=%s emailed_at=%v", assignmentStatus, couponStatus, emailedAt)
	}
	var couponActivityTypes int
	_ = env.pool.QueryRow(t.Context(), `
		SELECT count(DISTINCT activity_type) FROM crm_lead_activities
		WHERE lead_id=$1 AND activity_type IN ('coupon_assigned','coupon_emailed')`, leadID).Scan(&couponActivityTypes)
	if couponActivityTypes != 2 {
		t.Fatalf("coupon assigned/emailed timeline events = %d, want 2", couponActivityTypes)
	}

	// Deliver the email through the provider webhook.
	eventTime := time.Now().UTC().Format(time.RFC3339)
	resp, body = crmWebhook(t, env, fmt.Sprintf(`{"type":"delivered","message_id":"%s","timestamp":"%s"}`, providerID, eventTime), time.Now().Unix(), "attr-delivered-1")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("deliver attribution email: %d %s", resp.StatusCode, body)
	}

	// Click the coupon redemption link -> clicked tracking + satt token, coupon viewed.
	var clickToken, destination string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT token, original_url FROM crm_email_tracking_links
		WHERE email_log_id=$1 AND original_url LIKE '%coupon=%' ORDER BY created_at LIMIT 1`, logID).Scan(&clickToken, &destination); err != nil {
		t.Fatalf("coupon tracking link: %v", err)
	}
	resp, _ = crmGetNoRedirect(t, env, "/api/v1/public/crm/track/click/"+clickToken, "Mozilla/5.0 Chrome/120")
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("coupon link click status = %d", resp.StatusCode)
	}
	redirectURL, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect: %v", err)
	}
	satt := redirectURL.Query().Get("satt")
	if satt == "" || redirectURL.Query().Get("coupon") != couponCode {
		t.Fatalf("coupon click redirect missing attribution/coupon: %s", redirectURL.String())
	}
	var viewedStatus string
	var clickedAt *time.Time
	_ = env.pool.QueryRow(t.Context(), `
		SELECT a.status, a.clicked_at FROM crm_coupon_assignments a
		JOIN crm_coupons c ON c.id=a.coupon_id WHERE c.code=$1 AND a.lead_id=$2`, couponCode, leadID).
		Scan(&viewedStatus, &clickedAt)
	if viewedStatus != "viewed" || clickedAt == nil {
		t.Fatalf("coupon view tracking wrong: status=%s clicked_at=%v", viewedStatus, clickedAt)
	}

	// Signup with the opaque attribution token and coupon code.
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email": "attribution@lead.test", "password": "SuperSecret123",
		"display_name": "Attribution Owner", "business_name": "Attribution Garments",
		"attribution_token": satt, "coupon_code": couponCode,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("attributed register: %d %s", resp.StatusCode, body)
	}
	var regOut struct {
		Data struct {
			SessionToken string `json:"session_token"`
			ActiveTenant struct {
				ID string `json:"id"`
			} `json:"active_tenant"`
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &regOut); err != nil {
		t.Fatalf("decode register: %v", err)
	}
	newToken, newTenantID := regOut.Data.SessionToken, regOut.Data.ActiveTenant.ID
	newUserID := regOut.Data.User.ID

	var attrStatus, matchMethod, regSource, attrLeadID, attrCampaignID, attrEmailLogID, attrCoupon string
	var firstTouchCampaign, lastTouchCampaign *string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT status, match_method, registration_source, COALESCE(lead_id::text,''),
		       COALESCE(attributed_campaign_id::text,''), COALESCE(attributed_email_log_id::text,''),
		       COALESCE(coupon_code,''), first_touch_campaign_id::text, last_touch_campaign_id::text
		FROM crm_signup_attributions WHERE tenant_id=$1`, newTenantID).
		Scan(&attrStatus, &matchMethod, &regSource, &attrLeadID, &attrCampaignID, &attrEmailLogID, &attrCoupon,
			&firstTouchCampaign, &lastTouchCampaign); err != nil {
		t.Fatalf("signup attribution row: %v", err)
	}
	if attrStatus != "attributed" || matchMethod != "token_email_match" || regSource != "email_click" ||
		attrLeadID != leadID || attrCampaignID != campaignID || attrEmailLogID != logID || attrCoupon != couponCode {
		t.Fatalf("attribution wrong: status=%s method=%s source=%s lead=%s campaign=%s email_log=%s coupon=%s",
			attrStatus, matchMethod, regSource, attrLeadID, attrCampaignID, attrEmailLogID, attrCoupon)
	}
	if firstTouchCampaign == nil || *firstTouchCampaign != campaignID || lastTouchCampaign == nil || *lastTouchCampaign != campaignID {
		t.Fatalf("first/last touch not recorded: %v %v", firstTouchCampaign, lastTouchCampaign)
	}
	var leadStatus, leadTenant, leadPaymentStatus string
	var milestonesRaw []byte
	var convertedAt *time.Time
	if err := env.pool.QueryRow(t.Context(), `
		SELECT status_code, COALESCE(conversion_tenant_id::text,''), COALESCE(payment_status,''), milestones, converted_at
		FROM crm_leads WHERE id=$1`, leadID).Scan(&leadStatus, &leadTenant, &leadPaymentStatus, &milestonesRaw, &convertedAt); err != nil {
		t.Fatalf("lead after signup: %v", err)
	}
	var milestones map[string]any
	_ = json.Unmarshal(milestonesRaw, &milestones)
	if leadStatus != "converted" || leadTenant != newTenantID || convertedAt == nil ||
		milestones["account_created"] == nil || milestones["trial_started"] == nil {
		t.Fatalf("lead not converted/milestones wrong: status=%s tenant=%s converted=%v milestones=%v", leadStatus, leadTenant, convertedAt, milestones)
	}
	var signupConversionCount, trialConversionCount, conversionRows int
	_ = env.pool.QueryRow(t.Context(), `
		SELECT count(*) FILTER (WHERE conversion_type='signup'), count(*) FILTER (WHERE conversion_type='trial')
		FROM crm_campaign_conversions WHERE campaign_id=$1`, campaignID).Scan(&signupConversionCount, &trialConversionCount)
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_conversions WHERE lead_id=$1 AND tenant_id=$2`, leadID, newTenantID).Scan(&conversionRows)
	if signupConversionCount != 1 || trialConversionCount != 1 || conversionRows != 1 {
		t.Fatalf("campaign conversions signup=%d trial=%d crm_conversions=%d", signupConversionCount, trialConversionCount, conversionRows)
	}
	var redID, redStatus, redPayment, redLead, redTenant string
	var finalPrice, discountApplied, originalPrice string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT id::text, redemption_status, payment_status, COALESCE(lead_id::text,''), COALESCE(tenant_id::text,''),
		       final_price::text, discount_applied::text, original_price::text
		FROM crm_coupon_redemptions WHERE coupon_code=$1 AND tenant_id=$2`, couponCode, newTenantID).
		Scan(&redID, &redStatus, &redPayment, &redLead, &redTenant, &finalPrice, &discountApplied, &originalPrice); err != nil {
		t.Fatalf("signup coupon redemption: %v", err)
	}
	// Signup provisions the configured default plan (enterprise in tests), so
	// the signup coupon application is priced against that plan.
	if redStatus != "applied" || redPayment != "pending" || redLead != leadID || redTenant != newTenantID ||
		!strings.HasPrefix(finalPrice, "7499.25") || !strings.HasPrefix(discountApplied, "2499.75") || !strings.HasPrefix(originalPrice, "9999") {
		t.Fatalf("signup redemption wrong: status=%s pay=%s lead=%s tenant=%s final=%s discount=%s original=%s",
			redStatus, redPayment, redLead, redTenant, finalPrice, discountApplied, originalPrice)
	}
	var signupActivity, couponAppliedActivity int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_lead_activities WHERE lead_id=$1 AND activity_type='signup'`, leadID).Scan(&signupActivity)
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_lead_activities WHERE lead_id=$1 AND activity_type='coupon_applied'`, leadID).Scan(&couponAppliedActivity)
	if signupActivity != 1 || couponAppliedActivity != 1 {
		t.Fatalf("signup/coupon timeline activities signup=%d coupon_applied=%d", signupActivity, couponAppliedActivity)
	}

	// Checkout with the CRM coupon: server-side pricing and pending application.
	var starterID string
	if err := env.pool.QueryRow(t.Context(), `SELECT id::text FROM plans WHERE code='starter'`).Scan(&starterID); err != nil {
		t.Fatalf("starter plan: %v", err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/subscription/checkout", newToken, map[string]any{
		"plan_id": starterID, "coupon_code": couponCode,
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		// Payment provider is intentionally not configured in tests.
		t.Fatalf("paid checkout without provider status = %d, body=%s", resp.StatusCode, body)
	}
	// Provider configuration failure compensates the pending checkout:
	// checkout and reservation are closed so no orphan pending state or held
	// coupon quota remains.
	var failedCheckoutID, failedCheckoutStatus, failedRedemptionStatus, failedPaymentStatus string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT id::text, status FROM subscription_checkouts
		WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 1`, newTenantID).Scan(&failedCheckoutID, &failedCheckoutStatus); err != nil {
		t.Fatalf("failed checkout row: %v", err)
	}
	if failedCheckoutStatus != checkoutStatusCancelled {
		t.Fatalf("provider-not-configured checkout status = %s, want cancelled", failedCheckoutStatus)
	}
	_ = env.pool.QueryRow(t.Context(), `
		SELECT redemption_status, payment_status FROM crm_coupon_redemptions
		WHERE subscription_checkout_id=$1`, failedCheckoutID).Scan(&failedRedemptionStatus, &failedPaymentStatus)
	if failedRedemptionStatus != "cancelled" || failedPaymentStatus != "not_applicable" {
		t.Fatalf("compensated redemption = %s/%s, want cancelled/not_applicable", failedRedemptionStatus, failedPaymentStatus)
	}
	// Create a fresh pending checkout through the core path (as a configured
	// provider would) to exercise successful coupon activation.
	api := &API{pool: env.pool}
	pricing, err := api.createSubscriptionCheckout(t.Context(), newTenantID, newUserID, starterID, couponCode)
	if err != nil {
		t.Fatalf("create pending coupon checkout: %v", err)
	}
	checkoutID := pricing.ID
	var checkoutCRMCode string
	var gross, discountAmt, amount string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT COALESCE(crm_coupon_code,''), gross_amount::text, discount_amount::text, amount::text
		FROM subscription_checkouts WHERE tenant_id=$1 AND id=$2`, newTenantID, checkoutID).
		Scan(&checkoutCRMCode, &gross, &discountAmt, &amount); err != nil {
		t.Fatalf("checkout row: %v", err)
	}
	if checkoutCRMCode != couponCode || !strings.HasPrefix(gross, "1499") || !strings.HasPrefix(discountAmt, "374.75") || !strings.HasPrefix(amount, "1124.25") {
		t.Fatalf("checkout coupon pricing wrong: code=%s gross=%s discount=%s amount=%s", checkoutCRMCode, gross, discountAmt, amount)
	}
	var redemptionCountForCoupon int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_coupon_redemptions WHERE coupon_code=$1 AND tenant_id=$2 AND redemption_status IN ('applied','redeemed','payment_completed')`, couponCode, newTenantID).Scan(&redemptionCountForCoupon)
	if redemptionCountForCoupon != 1 {
		t.Fatalf("checkout duplicated redemption rows: %d", redemptionCountForCoupon)
	}
	var checkoutRedemptionID, checkoutRedemptionStatus string
	_ = env.pool.QueryRow(t.Context(), `SELECT id::text, redemption_status FROM crm_coupon_redemptions WHERE subscription_checkout_id=$1`, checkoutID).Scan(&checkoutRedemptionID, &checkoutRedemptionStatus)
	if checkoutRedemptionStatus != "applied" {
		t.Fatalf("checkout redemption status = %s, want applied before payment", checkoutRedemptionStatus)
	}

	// Simulate gateway payment completion through the existing activation path.
	if err := api.activateSubscriptionCheckout(t.Context(), newTenantID, checkoutID, "provider-coupon-paid"); err != nil {
		t.Fatalf("activate coupon checkout: %v", err)
	}
	var finalRedStatus, finalPaymentStatus, couponStatusFinal, assignmentStatusFinal string
	var redeemedCount int
	var paymentCompletedAt *time.Time
	if err := env.pool.QueryRow(t.Context(), `
		SELECT redemption_status, payment_status, payment_completed_at FROM crm_coupon_redemptions WHERE id=$1`, checkoutRedemptionID).
		Scan(&finalRedStatus, &finalPaymentStatus, &paymentCompletedAt); err != nil {
		t.Fatalf("final redemption: %v", err)
	}
	if finalRedStatus != "payment_completed" || finalPaymentStatus != "paid" || paymentCompletedAt == nil {
		t.Fatalf("redemption after payment wrong: status=%s payment=%s at=%v", finalRedStatus, finalPaymentStatus, paymentCompletedAt)
	}
	_ = env.pool.QueryRow(t.Context(), `SELECT status, redeemed_count FROM crm_coupons WHERE code=$1`, couponCode).Scan(&couponStatusFinal, &redeemedCount)
	_ = env.pool.QueryRow(t.Context(), `
		SELECT a.status FROM crm_coupon_assignments a JOIN crm_coupons c ON c.id=a.coupon_id
		WHERE c.code=$1 AND a.lead_id=$2`, couponCode, leadID).Scan(&assignmentStatusFinal)
	if couponStatusFinal != "redeemed" || redeemedCount != 1 || assignmentStatusFinal != "redeemed" {
		t.Fatalf("coupon/assignment redeemed state wrong: coupon=%s redeemed=%d assignment=%s", couponStatusFinal, redeemedCount, assignmentStatusFinal)
	}
	_ = env.pool.QueryRow(t.Context(), `SELECT status_code, COALESCE(payment_status,'') FROM crm_leads WHERE id=$1`, leadID).
		Scan(&leadStatus, &leadPaymentStatus)
	var paymentMilestoneCount int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_leads WHERE id=$1 AND milestones ? 'first_payment_received'`, leadID).Scan(&paymentMilestoneCount)
	if leadStatus != "converted" || leadPaymentStatus != "paid" || paymentMilestoneCount != 1 {
		t.Fatalf("lead after payment wrong: status=%s payment=%s milestone=%d", leadStatus, leadPaymentStatus, paymentMilestoneCount)
	}
	var paymentRevenue string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT revenue::text FROM crm_campaign_conversions WHERE campaign_id=$1 AND conversion_type='payment'`, campaignID).
		Scan(&paymentRevenue); err != nil {
		t.Fatalf("campaign payment conversion: %v", err)
	}
	if !strings.HasPrefix(paymentRevenue, "1124.25") {
		t.Fatalf("campaign payment revenue = %s, want 1124.25", paymentRevenue)
	}
	var redeemedActivity, paidActivity int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_lead_activities WHERE lead_id=$1 AND activity_type='coupon_redeemed'`, leadID).Scan(&redeemedActivity)
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_lead_activities WHERE lead_id=$1 AND activity_type='payment_completed'`, leadID).Scan(&paidActivity)
	if redeemedActivity != 1 || paidActivity != 1 {
		t.Fatalf("coupon/payment timeline activities redeemed=%d paid=%d", redeemedActivity, paidActivity)
	}
	var fitScore, engagementScore int
	_ = env.pool.QueryRow(t.Context(), `SELECT current_lead_score, engagement_score FROM crm_leads WHERE id=$1`, leadID).Scan(&fitScore, &engagementScore)
	if engagementScore != 100 || fitScore != 20 {
		t.Fatalf("scores after payment fit=%d engagement=%d, want fit 20 engagement 100", fitScore, engagementScore)
	}

	// Campaign analytics with formulas, denominators and filters.
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/analytics/campaigns?campaign_id="+campaignID, token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("campaign analytics: %d %s", resp.StatusCode, body)
	}
	analytics := dataMap(t, body)
	if analytics["estimated_open_metrics"] != true {
		t.Fatal("analytics must label open metrics as estimated")
	}
	summary := analytics["summary"].(map[string]any)
	if num(summary["attempted"]) != 1 || num(summary["delivered"]) != 1 || num(summary["unique_clicks"]) != 1 ||
		num(summary["signup_conversions"]) != 1 || num(summary["trial_registrations"]) != 1 ||
		num(summary["paying_customers"]) != 1 || num(summary["coupon_assignments"]) != 1 ||
		num(summary["coupon_redemptions"]) != 1 || num(summary["successful_coupon_payments"]) != 1 ||
		num(summary["revenue_attributed"]) != 1124.25 || num(summary["average_revenue_per_converted_lead"]) != 1124.25 ||
		num(summary["campaign_conversion_rate"]) != 100 || num(summary["delivery_rate"]) != 100 {
		t.Fatalf("analytics summary wrong: %v", summary)
	}

	// Shared coupon total redemption limit is enforced during signup coupon application
	// (registration still succeeds and is marked unattributed).
	resp, body = env.do(t, http.MethodPut, "/api/v1/platform/crm/settings", token, map[string]any{"signup_unmatched_action": "record_unattributed"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set unmatched action: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email": "shared1@signup.test", "password": "SuperSecret123", "display_name": "Shared One",
		"business_name": "Shared One Works", "coupon_code": "SEWIO20",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("shared coupon signup 1: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email": "shared2@signup.test", "password": "SuperSecret123", "display_name": "Shared Two",
		"business_name": "Shared Two Works", "coupon_code": "SEWIO20",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("shared coupon signup 2: %d %s", resp.StatusCode, body)
	}
	var sharedRedemptions int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_coupon_redemptions WHERE coupon_code='SEWIO20'`).Scan(&sharedRedemptions)
	if sharedRedemptions != 1 {
		t.Fatalf("shared coupon redemptions = %d, want 1 (max total limit)", sharedRedemptions)
	}
	_ = sharedID

	// Mismatched signup email with a click token is NOT merged; admin reconciles manually.
	// Click the signup link again for a fresh (unused) opaque attribution token.
	var signupLinkToken string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT token FROM crm_email_tracking_links
		WHERE email_log_id=$1 AND original_url LIKE '%/signup%' LIMIT 1`, logID).Scan(&signupLinkToken); err != nil {
		t.Fatalf("signup link token: %v", err)
	}
	resp, _ = crmGetNoRedirect(t, env, "/api/v1/public/crm/track/click/"+signupLinkToken, "Mozilla/5.0 Chrome/120")
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("second signup link click status = %d", resp.StatusCode)
	}
	freshURL, _ := url.Parse(resp.Header.Get("Location"))
	freshSatt := freshURL.Query().Get("satt")
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email": "different-person@lead.test", "password": "SuperSecret123", "display_name": "Different Person",
		"business_name": "Different Works", "attribution_token": freshSatt,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("mismatched signup: %d %s", resp.StatusCode, body)
	}
	var mismatch struct {
		Data struct {
			ActiveTenant struct {
				ID string `json:"id"`
			} `json:"active_tenant"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &mismatch)
	mismatchTenant := mismatch.Data.ActiveTenant.ID
	var mismatchAttrID, mismatchStatus, mismatchLead string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT id::text, status, COALESCE(lead_id::text,'') FROM crm_signup_attributions WHERE tenant_id=$1`, mismatchTenant).
		Scan(&mismatchAttrID, &mismatchStatus, &mismatchLead); err != nil {
		t.Fatalf("mismatch attribution: %v", err)
	}
	if mismatchStatus != "needs_review" || mismatchLead != "" {
		t.Fatalf("mismatched signup should not merge: status=%s lead=%s", mismatchStatus, mismatchLead)
	}
	// Manual reconciliation links the needs_review attribution to an unlinked CRM lead.
	reconcileLead := createTestLead(t, env, token, map[string]any{
		"company_name": "Reconciled Garments", "contact_name": "Reconciled", "email": "reconcile@lead.test",
	})
	reconcileLeadID := reconcileLead["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/attributions/"+mismatchAttrID+"/reconcile", token, map[string]any{
		"lead_id": reconcileLeadID, "reason": "Verified same business",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reconcile attribution: %d %s", resp.StatusCode, body)
	}
	_ = env.pool.QueryRow(t.Context(), `SELECT status, COALESCE(lead_id::text,'') FROM crm_signup_attributions WHERE id=$1`, mismatchAttrID).Scan(&mismatchStatus, &mismatchLead)
	if mismatchStatus != "manual" || mismatchLead != reconcileLeadID {
		t.Fatalf("reconciliation did not link: status=%s lead=%s", mismatchStatus, mismatchLead)
	}
	var reconciledStatus, reconciledTenant string
	_ = env.pool.QueryRow(t.Context(), `SELECT status_code, COALESCE(conversion_tenant_id::text,'') FROM crm_leads WHERE id=$1`, reconcileLeadID).Scan(&reconciledStatus, &reconciledTenant)
	if reconciledStatus != "converted" || reconciledTenant != mismatchTenant {
		t.Fatalf("reconciled lead not linked: status=%s tenant=%s", reconciledStatus, reconciledTenant)
	}
}

func TestCRMCouponAssignmentFailurePreventsSend(t *testing.T) {
	env, token, _, _ := crmSetup(t)
	ist, _ := time.LoadLocation("Asia/Kolkata")
	realNow := time.Now().In(ist)
	current := time.Date(realNow.Year(), realNow.Month(), realNow.Day()+1, 10, 0, 0, 0, ist)
	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/crm/email-templates", token, map[string]any{
		"key": "coupon_required", "name": "Coupon required", "category": "offer",
		"subject": "Offer for {{company_name}}", "body": "Coupon {{coupon_code}} redeem {{coupon_redemption_url}}",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("template: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/coupon-campaigns", token, map[string]any{
		"name": "Unique coupon campaign", "mode": "unique", "code_prefix": "SAFE",
		"discount_type": "fixed", "discount_value": "100", "status": "active",
		"expires_at": time.Now().AddDate(0, 1, 0).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("coupon campaign: %d %s", resp.StatusCode, body)
	}
	couponCampaignID := dataMap(t, body)["id"].(string)
	lead := createTestLead(t, env, token, map[string]any{
		"company_name": "No Coupon Garments", "contact_name": "No Coupon", "email": "nocoupon@lead.test",
	})
	leadID := lead["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Coupon required campaign", "lead_ids": []string{leadID},
		"steps":              []map[string]any{{"step_no": 1, "day_offset": 0, "template_key": "coupon_required"}},
		"coupon_campaign_id": couponCampaignID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("campaign: %d %s", resp.StatusCode, body)
	}
	campaignID := dataMap(t, body)["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns/"+campaignID+"/activate", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate: %d %s", resp.StatusCode, body)
	}
	// Pause the coupon campaign before the worker runs -> assignment must fail.
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/crm/coupon-campaigns/"+couponCampaignID, token, map[string]any{"status": "paused"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pause coupon campaign: %d %s", resp.StatusCode, body)
	}
	sender := &crmFakeSender{}
	worker := crm.NewWorker(env.pool, crm.WithSender(sender), crm.WithBaseURL("http://localhost:5173"),
		crm.WithNow(func() time.Time { return current }))
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker coupon failure: %v", err)
	}
	if sender.count() != 0 {
		t.Fatalf("email sent despite coupon assignment failure (%d messages)", sender.count())
	}
	var recipientStatus, stopReason string
	_ = env.pool.QueryRow(t.Context(), `
		SELECT status, COALESCE(stop_reason,'') FROM crm_campaign_recipients
		WHERE campaign_id=$1 AND lead_id=$2`, campaignID, leadID).Scan(&recipientStatus, &stopReason)
	if recipientStatus != "stopped" || stopReason != "coupon_unavailable" {
		t.Fatalf("recipient state after coupon failure = %s/%s, want stopped/coupon_unavailable", recipientStatus, stopReason)
	}
}
