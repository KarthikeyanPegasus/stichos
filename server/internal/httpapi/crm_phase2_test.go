package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/notify"
)

type phase2FailingSender struct{}

func (phase2FailingSender) Channel() string { return "email" }
func (phase2FailingSender) Send(context.Context, notify.Message) (string, error) {
	return "", errors.New("smtp 421 temporary provider outage")
}

func phase2SendCampaign(t *testing.T, env *testEnv, token string, sender notify.Sender) (leadID, campaignID, logID string) {
	t.Helper()
	var adminID string
	if err := env.pool.QueryRow(t.Context(), `SELECT id::text FROM users WHERE email='crm-admin@sewio.test'`).Scan(&adminID); err != nil {
		t.Fatalf("admin id: %v", err)
	}
	lead := createTestLead(t, env, token, map[string]any{
		"company_name": "Phase2 Garments", "contact_name": "Phase2 Contact",
		"email": "phase2@lead.test", "city": "Tiruppur", "assigned_to": adminID,
	})
	leadID = lead["id"].(string)
	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/crm/email-templates", token, map[string]any{
		"key": "phase2_template", "name": "Phase 2 template", "category": "sequence",
		"subject": "Hello {{contact_name}}", "body": "Hello {{contact_name}},\n\nPricing: https://sewio.test/pricing\n",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create template: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Phase 2 campaign", "lead_ids": []string{leadID},
		"steps":                 []map[string]any{{"step_no": 1, "day_offset": 0, "template_key": "phase2_template"}},
		"open_tracking_enabled": true, "click_tracking_enabled": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create campaign: %d %s", resp.StatusCode, body)
	}
	campaignID = dataMap(t, body)["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns/"+campaignID+"/activate", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate campaign: %d %s", resp.StatusCode, body)
	}
	ist, _ := time.LoadLocation("Asia/Kolkata")
	realNow := time.Now().In(ist)
	current := time.Date(realNow.Year(), realNow.Month(), realNow.Day()+1, 10, 0, 0, 0, ist)
	worker := crm.NewWorker(env.pool, crm.WithSender(sender), crm.WithBaseURL("http://localhost:5173"), crm.WithNow(func() time.Time { return current }))
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("crm worker: %v", err)
	}
	if err := env.pool.QueryRow(t.Context(), `
		SELECT id::text FROM crm_email_logs WHERE campaign_id=$1 AND lead_id=$2 ORDER BY created_at DESC LIMIT 1`,
		campaignID, leadID).Scan(&logID); err != nil {
		t.Fatalf("load email log: %v", err)
	}
	return leadID, campaignID, logID
}

func TestCRMPhase2DeliveryStateMachineAndWebhookEventIdempotency(t *testing.T) {
	env, token, _, _ := crmSetup(t)
	sender := &crmFakeSender{}
	leadID, campaignID, logID := phase2SendCampaign(t, env, token, sender)
	if sender.count() != 1 {
		t.Fatalf("sent emails = %d, want 1", sender.count())
	}
	var status, deliveryStatus, providerID string
	var deliveredAt *time.Time
	if err := env.pool.QueryRow(t.Context(), `
		SELECT status, delivery_status, COALESCE(provider_message_id,''), delivered_at FROM crm_email_logs WHERE id=$1`, logID).
		Scan(&status, &deliveryStatus, &providerID, &deliveredAt); err != nil {
		t.Fatal(err)
	}
	if status != "sent" || deliveryStatus != "accepted" || providerID == "" || deliveredAt != nil {
		t.Fatalf("provider acceptance must not be treated as delivered: status=%s delivery=%s provider=%s delivered_at=%v",
			status, deliveryStatus, providerID, deliveredAt)
	}
	eventTime := time.Now().UTC().Format(time.RFC3339)
	deliveredPayload := fmt.Sprintf(`{"events":[{"type":"delivered","event_id":"evt-del-1","message_id":"%s","timestamp":"%s","response":"250 2.0.0 OK"}]}`, providerID, eventTime)
	resp, body := crmWebhook(t, env, deliveredPayload, time.Now().Unix(), "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"processed":1`) {
		t.Fatalf("delivered webhook: %d %s", resp.StatusCode, body)
	}
	if err := env.pool.QueryRow(t.Context(), `SELECT delivery_status, delivered_at FROM crm_email_logs WHERE id=$1`, logID).
		Scan(&deliveryStatus, &deliveredAt); err != nil {
		t.Fatal(err)
	}
	if deliveryStatus != "delivered" || deliveredAt == nil {
		t.Fatalf("provider-confirmed delivered not recorded: delivery=%s delivered_at=%v", deliveryStatus, deliveredAt)
	}
	duplicateBody := fmt.Sprintf(`{"events":[{"type":"delivered","event_id":"evt-del-1","message_id":"%s","timestamp":"%s","response":"duplicate retry"}]}`, providerID, eventTime)
	resp, body = crmWebhook(t, env, duplicateBody, time.Now().Unix(), "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"duplicates":1`) || !strings.Contains(string(body), `"processed":0`) {
		t.Fatalf("duplicate provider event not deduped: %d %s", resp.StatusCode, body)
	}
	var deliveredEvents, deliveredActivities int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_email_events WHERE email_log_id=$1 AND event_type='delivered'`, logID).Scan(&deliveredEvents)
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_lead_activities WHERE lead_id=$1 AND activity_type='email_delivered'`, leadID).Scan(&deliveredActivities)
	if deliveredEvents != 1 || deliveredActivities != 1 {
		t.Fatalf("duplicate delivered event changed history: events=%d activities=%d", deliveredEvents, deliveredActivities)
	}

	deferredAfterDelivered := fmt.Sprintf(`{"events":[{"type":"deferred","event_id":"evt-def-after-del","message_id":"%s","reason":"421 temporary","timestamp":"%s"}]}`, providerID, eventTime)
	resp, body = crmWebhook(t, env, deferredAfterDelivered, time.Now().Unix(), "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"processed":1`) {
		t.Fatalf("deferred callback: %d %s", resp.StatusCode, body)
	}
	_ = env.pool.QueryRow(t.Context(), `SELECT delivery_status FROM crm_email_logs WHERE id=$1`, logID).Scan(&deliveryStatus)
	if deliveryStatus != "delivered" {
		t.Fatalf("deferred callback regressed delivered state to %s", deliveryStatus)
	}
	bounceAfterDelivered := fmt.Sprintf(`{"event":"bounce","event_id":"evt-bounce-after-del","MessageID":"%s","hard_bounce":true,"error":"550 late bounce","time":%d}`, providerID, time.Now().Unix())
	resp, body = crmWebhook(t, env, bounceAfterDelivered, time.Now().Unix(), "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"processed":1`) {
		t.Fatalf("bounce callback: %d %s", resp.StatusCode, body)
	}
	_ = env.pool.QueryRow(t.Context(), `SELECT delivery_status, status FROM crm_email_logs WHERE id=$1`, logID).Scan(&deliveryStatus, &status)
	if deliveryStatus != "delivered" {
		t.Fatalf("late bounce callback regressed delivered state to %s/%s", deliveryStatus, status)
	}
	sentPayload := fmt.Sprintf(`{"event":"sent","event_id":"evt-sent-ignored","MessageID":"%s","time":%d}`, providerID, time.Now().Unix())
	resp, body = crmWebhook(t, env, sentPayload, time.Now().Unix(), "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ignored":1`) || !strings.Contains(string(body), `"processed":0`) {
		t.Fatalf("mailjet sent event should be ignored: %d %s", resp.StatusCode, body)
	}

	secondID := "phase2-second-" + fmt.Sprintf("%d", time.Now().UnixNano())
	if _, err := env.pool.Exec(t.Context(), `
		INSERT INTO crm_email_logs
			(campaign_id, lead_id, template_key, to_email, subject, body, status, delivery_status,
			 provider, provider_message_id, idempotency_key, attempt_count, sent_at, scheduled_for)
		VALUES ($1,$2,'phase2_template','phase2@lead.test','Second','Body','sent','accepted',
		        'email',$3,$4,1,now(),now())`, campaignID, leadID, secondID, "phase2-idem-"+secondID); err != nil {
		t.Fatal(err)
	}
	var secondLogID string
	if err := env.pool.QueryRow(t.Context(), `SELECT id::text FROM crm_email_logs WHERE provider_message_id=$1`, secondID).Scan(&secondLogID); err != nil {
		t.Fatal(err)
	}
	deferredPayload := fmt.Sprintf(`{"events":[{"type":"deferred","event_id":"evt-2-def","message_id":"%s","reason":"421 try later","timestamp":"%s"}]}`, secondID, eventTime)
	resp, body = crmWebhook(t, env, deferredPayload, time.Now().Unix(), "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second deferred: %d %s", resp.StatusCode, body)
	}
	_ = env.pool.QueryRow(t.Context(), `SELECT delivery_status FROM crm_email_logs WHERE id=$1`, secondLogID).Scan(&deliveryStatus)
	if deliveryStatus != "deferred" {
		t.Fatalf("deferred state = %s, want deferred", deliveryStatus)
	}
	secondDelivered := fmt.Sprintf(`{"events":[{"type":"delivered","event_id":"evt-2-del","message_id":"%s","timestamp":"%s"}]}`, secondID, eventTime)
	resp, body = crmWebhook(t, env, secondDelivered, time.Now().Unix(), "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"processed":1`) {
		t.Fatalf("second delivered: %d %s", resp.StatusCode, body)
	}
	_ = env.pool.QueryRow(t.Context(), `SELECT delivery_status, delivered_at FROM crm_email_logs WHERE id=$1`, secondLogID).Scan(&deliveryStatus, &deliveredAt)
	if deliveryStatus != "delivered" || deliveredAt == nil {
		t.Fatalf("deferred -> delivered progression failed: %s/%v", deliveryStatus, deliveredAt)
	}
	openPayload := fmt.Sprintf(`{"events":[{"type":"open","event_id":"evt-open-1","message_id":"%s","timestamp":"%s","user_agent":"Mozilla/5.0"}]}`, secondID, eventTime)
	for i := 0; i < 2; i++ {
		resp, body = crmWebhook(t, env, openPayload, time.Now().Unix(), "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("open callback %d: %d %s", i, resp.StatusCode, body)
		}
	}
	var totalOpens int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_email_events WHERE email_log_id=$1 AND event_type='opened'`, secondLogID).Scan(&totalOpens)
	if totalOpens != 1 {
		t.Fatalf("duplicate open event inflated total opens: %d", totalOpens)
	}
}

func TestCRMPhase2SendFailureDeliveryState(t *testing.T) {
	env, token, _, _ := crmSetup(t)
	_, _, logID := phase2SendCampaign(t, env, token, phase2FailingSender{})
	var status, deliveryStatus string
	if err := env.pool.QueryRow(t.Context(), `SELECT status, delivery_status FROM crm_email_logs WHERE id=$1`, logID).Scan(&status, &deliveryStatus); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || deliveryStatus != "failed" {
		t.Fatalf("send failure state wrong: status=%s delivery=%s, want failed/failed", status, deliveryStatus)
	}
}
