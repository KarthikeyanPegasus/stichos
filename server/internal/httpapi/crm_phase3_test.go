package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/notifications"
	"github.com/sewio/sewio/internal/notify"
)

type phase3FlakySender struct {
	mu         sync.Mutex
	failCount  int
	permanent  bool
	failAlways bool
	msgs       []notify.Message
}

func (f *phase3FlakySender) Channel() string { return "email" }
func (f *phase3FlakySender) Send(_ context.Context, m notify.Message) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failAlways {
		if f.permanent {
			return "", &notify.PermanentError{Err: errors.New("550 permanent mailbox rejection")}
		}
		return "", errors.New("421 temporary provider outage")
	}
	if f.failCount > 0 {
		f.failCount--
		return "", errors.New("421 temporary provider outage")
	}
	if f.permanent {
		return "", &notify.PermanentError{Err: errors.New("550 permanent mailbox rejection")}
	}
	f.msgs = append(f.msgs, m)
	return "phase3-provider-" + itoa(len(f.msgs)), nil
}
func (f *phase3FlakySender) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.msgs)
}

func phase3SetPolicy(t *testing.T, env *testEnv, rateLimit, maxAttempts, backoff, maxBackoff int) {
	t.Helper()
	raw, _ := json.Marshal(map[string]int{
		"rate_limit_per_minute": rateLimit, "max_attempts": maxAttempts,
		"backoff_seconds": backoff, "max_backoff_seconds": maxBackoff,
	})
	if _, err := env.pool.Exec(t.Context(), `
		UPDATE notification_global_settings SET value=$1::jsonb WHERE key='delivery'`, string(raw)); err != nil {
		t.Fatal(err)
	}
}

func phase3ResetSendWindow(t *testing.T, env *testEnv) {
	t.Helper()
	// Reset the shared window and keep token buckets fresh for deterministic
	// multi-worker rate-limit assertions.
	if _, err := env.pool.Exec(t.Context(), `DELETE FROM notification_send_windows`); err != nil {
		t.Fatal(err)
	}
}

func phase3SetupCampaign(t *testing.T, env *testEnv, token string) (leadID, campaignID string, current time.Time) {
	t.Helper()
	var adminID string
	if err := env.pool.QueryRow(t.Context(), `SELECT id::text FROM users WHERE email='crm-admin@sewio.test'`).Scan(&adminID); err != nil {
		t.Fatalf("admin id: %v", err)
	}
	lead := createTestLead(t, env, token, map[string]any{
		"company_name": "Phase3 Garments", "contact_name": "Phase3 Contact",
		"email": "phase3@lead.test", "city": "Tiruppur", "assigned_to": adminID,
	})
	leadID = lead["id"].(string)
	key := "phase3_template_" + strings.ReplaceAll(leadID, "-", "")[:8]
	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/crm/email-templates", token, map[string]any{
		"key": key, "name": "Phase 3 template", "category": "sequence",
		"subject": "Hello {{contact_name}}",
		"body":    "Hello {{contact_name}},\n\nPricing: https://sewio.test/pricing\nSignup: https://sewio.test/signup\nDemo: https://sewio.test/demo\n",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create template: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Phase 3 campaign", "lead_ids": []string{leadID},
		"steps":                 []map[string]any{{"step_no": 1, "day_offset": 0, "template_key": key}},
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
	current = time.Date(realNow.Year(), realNow.Month(), realNow.Day()+1, 10, 0, 0, 0, ist)
	return leadID, campaignID, current
}

func TestCRMPhase3RecurringCouponDisabled(t *testing.T) {
	env, token, _, _ := crmSetup(t)
	expires := time.Now().AddDate(0, 1, 0).Format("2006-01-02")
	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/crm/coupon-campaigns", token, map[string]any{
		"name": "Recurring unsupported", "mode": "shared", "shared_code": "RECUR1",
		"discount_type": "percentage", "discount_value": "10", "expires_at": expires,
		"discount_duration": "recurring", "status": "active",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "RECURRING_NOT_SUPPORTED") {
		t.Fatalf("recurring create should be rejected: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/coupon-campaigns", token, map[string]any{
		"name": "One time only", "mode": "shared", "shared_code": "ONETIME1",
		"discount_type": "percentage", "discount_value": "10", "expires_at": expires,
		"discount_duration": "one_time", "status": "active",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("one_time create: %d %s", resp.StatusCode, body)
	}
	id := dataMap(t, body)["id"].(string)
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/crm/coupon-campaigns/"+id, token, map[string]any{
		"discount_duration": "recurring",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "RECURRING_NOT_SUPPORTED") {
		t.Fatalf("recurring patch should be rejected: %d %s", resp.StatusCode, body)
	}
	// Even if a legacy row exists, validation refuses to apply recurring.
	if _, err := env.pool.Exec(t.Context(), `UPDATE crm_coupon_campaigns SET discount_duration='recurring' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/crm/coupons/validate", "", map[string]any{
		"code": "ONETIME1", "plan_code": "starter",
	})
	if resp.StatusCode != http.StatusOK || dataMap(t, body)["valid"] != false || dataMap(t, body)["reason"] != "RECURRING_NOT_SUPPORTED" {
		t.Fatalf("legacy recurring row must not apply: %d %s", resp.StatusCode, body)
	}
}

func TestCRMPhase3InternalNotificationRetryAndDeadLetter(t *testing.T) {
	env, _, _, adminEmail := crmSetup(t)
	var adminID string
	if err := env.pool.QueryRow(t.Context(), `SELECT id::text FROM users WHERE email=$1`, adminEmail).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	newNotification := func(title string, maxAttempts int) string {
		var id string
		if err := env.pool.QueryRow(t.Context(), `
			INSERT INTO crm_internal_notifications
				(user_id, kind, title, body, status, attempts, max_attempts, next_attempt_at)
			VALUES ($1,'demo_click',$2,'Body','queued',0,$3,now()-interval '1 minute')
			RETURNING id::text`, adminID, title, maxAttempts).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	// Transient failure retries then succeeds.
	id := newNotification("Transient internal", 2)
	sender := &phase3FlakySender{failCount: 1}
	worker := crm.NewWorker(env.pool, crm.WithSender(sender))
	if err := worker.ProcessInternalNotificationsOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	var status string
	var attempts int
	var nextAttempt time.Time
	if err := env.pool.QueryRow(t.Context(), `SELECT status, attempts, next_attempt_at FROM crm_internal_notifications WHERE id=$1`, id).
		Scan(&status, &attempts, &nextAttempt); err != nil {
		t.Fatal(err)
	}
	if status != "queued" || attempts != 1 || !nextAttempt.After(time.Now()) {
		t.Fatalf("transient retry state status=%s attempts=%d next=%v", status, attempts, nextAttempt)
	}
	if _, err := env.pool.Exec(t.Context(), `UPDATE crm_internal_notifications SET next_attempt_at=now()-interval '1 minute' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err := worker.ProcessInternalNotificationsOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	var providerMessageID string
	if err := env.pool.QueryRow(t.Context(), `SELECT status, attempts, COALESCE(provider_message_id,'') FROM crm_internal_notifications WHERE id=$1`, id).
		Scan(&status, &attempts, &providerMessageID); err != nil {
		t.Fatal(err)
	}
	if status != "sent" || attempts != 2 || providerMessageID == "" {
		t.Fatalf("retry success state status=%s attempts=%d provider_id=%s", status, attempts, providerMessageID)
	}
	// Exhausted transient attempts dead-letter.
	id2 := newNotification("Exhausted internal", 2)
	failing := &phase3FlakySender{failAlways: true}
	worker2 := crm.NewWorker(env.pool, crm.WithSender(failing))
	if err := worker2.ProcessInternalNotificationsOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(t.Context(), `UPDATE crm_internal_notifications SET next_attempt_at=now()-interval '1 minute' WHERE id=$1`, id2); err != nil {
		t.Fatal(err)
	}
	if err := worker2.ProcessInternalNotificationsOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	var deadLetterAt *time.Time
	if err := env.pool.QueryRow(t.Context(), `SELECT status, attempts, dead_letter_at FROM crm_internal_notifications WHERE id=$1`, id2).
		Scan(&status, &attempts, &deadLetterAt); err != nil {
		t.Fatal(err)
	}
	if status != "dead_letter" || attempts != 2 || deadLetterAt == nil {
		t.Fatalf("exhausted notification state status=%s attempts=%d dead=%v", status, attempts, deadLetterAt)
	}
	// Permanent failure dead-letters after first attempt.
	id3 := newNotification("Permanent internal", 5)
	worker3 := crm.NewWorker(env.pool, crm.WithSender(&phase3FlakySender{failAlways: true, permanent: true}))
	if err := worker3.ProcessInternalNotificationsOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(t.Context(), `SELECT status, attempts FROM crm_internal_notifications WHERE id=$1`, id3).
		Scan(&status, &attempts); err != nil {
		t.Fatal(err)
	}
	if status != "dead_letter" || attempts != 1 {
		t.Fatalf("permanent failure state status=%s attempts=%d", status, attempts)
	}
}

func TestCRMPhase3ScenarioD_CouponPendingExpiryReleasesQuota(t *testing.T) {
	env, token, _, _ := crmSetup(t)
	expires := time.Now().AddDate(0, 1, 0).Format("2006-01-02")
	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/crm/coupon-campaigns", token, map[string]any{
		"name": "Expiry quota campaign", "mode": "shared", "shared_code": "EXPIRY1",
		"discount_type": "percentage", "discount_value": "10", "expires_at": expires,
		"max_redemptions": 1, "max_redemptions_per_customer": 1,
		"new_customers_eligible": true, "existing_customers_eligible": true,
		"discount_duration": "one_time", "status": "active",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create coupon campaign: %d %s", resp.StatusCode, body)
	}
	campaignID := dataMap(t, body)["id"].(string)
	registerWithCoupon := func(email, business string) (tenantID string) {
		resp, body := env.do(t, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
			"email": email, "password": "SuperSecret123", "display_name": "Coupon Buyer",
			"business_name": business, "coupon_code": "EXPIRY1",
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("register %s: %d %s", email, resp.StatusCode, body)
		}
		var out struct {
			Data struct {
				ActiveTenant struct {
					ID string `json:"id"`
				} `json:"active_tenant"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatal(err)
		}
		return out.Data.ActiveTenant.ID
	}
	tenant1 := registerWithCoupon("phase3-coupon1@test.example", "Coupon One")
	tenant2 := registerWithCoupon("phase3-coupon2@test.example", "Coupon Two")
	var appliedCount int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM crm_coupon_redemptions
		WHERE coupon_campaign_id=$1 AND redemption_status='applied' AND tenant_id=$2`, campaignID, tenant1).Scan(&appliedCount); err != nil {
		t.Fatal(err)
	}
	if appliedCount != 1 {
		t.Fatalf("first coupon application = %d, want 1", appliedCount)
	}
	var tenant2Applied int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_coupon_redemptions WHERE coupon_campaign_id=$1 AND tenant_id=$2`, campaignID, tenant2).Scan(&tenant2Applied)
	if tenant2Applied != 0 {
		t.Fatalf("second customer exceeded total redemption limit: %d", tenant2Applied)
	}
	// Sweep after TTL releases the abandoned redemption and quota.
	future := crm.NewWorker(env.pool, crm.WithNow(func() time.Time { return time.Now().Add(48 * time.Hour) }))
	if err := future.ProcessCouponExpiryOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := future.ProcessCouponExpiryOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	var redemptionCount, couponCount int
	var redStatus string
	if err := env.pool.QueryRow(t.Context(), `SELECT redemption_status FROM crm_coupon_redemptions WHERE tenant_id=$1 AND coupon_campaign_id=$2`, tenant1, campaignID).Scan(&redStatus); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(t.Context(), `SELECT redemption_count FROM crm_coupons WHERE coupon_campaign_id=$1`, campaignID).Scan(&couponCount); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_coupon_redemptions WHERE coupon_campaign_id=$1 AND redemption_status='expired'`, campaignID).Scan(&redemptionCount); err != nil {
		t.Fatal(err)
	}
	if redStatus != "expired" || couponCount != 0 || redemptionCount != 1 {
		t.Fatalf("expiry release wrong: status=%s coupon_count=%d expired=%d", redStatus, couponCount, redemptionCount)
	}
	// Released quota is usable again by another customer.
	tenant3 := registerWithCoupon("phase3-coupon3@test.example", "Coupon Three")
	var tenant3Status string
	if err := env.pool.QueryRow(t.Context(), `SELECT redemption_status FROM crm_coupon_redemptions WHERE tenant_id=$1 AND coupon_campaign_id=$2`, tenant3, campaignID).Scan(&tenant3Status); err != nil {
		t.Fatal(err)
	}
	if tenant3Status != "applied" {
		t.Fatalf("released quota not reusable: status=%s", tenant3Status)
	}
	if err := env.pool.QueryRow(t.Context(), `SELECT redemption_count FROM crm_coupons WHERE coupon_campaign_id=$1`, campaignID).Scan(&couponCount); err != nil {
		t.Fatal(err)
	}
	if couponCount != 1 {
		t.Fatalf("coupon redemption_count after reuse = %d, want 1", couponCount)
	}
	// A completed payment is never expired or decremented.
	if _, err := env.pool.Exec(t.Context(), `
		UPDATE crm_coupon_redemptions SET redemption_status='payment_completed', payment_status='paid',
		       payment_completed_at=now() WHERE tenant_id=$1 AND coupon_campaign_id=$2`, tenant3, campaignID); err != nil {
		t.Fatal(err)
	}
	later := crm.NewWorker(env.pool, crm.WithNow(func() time.Time { return time.Now().Add(30 * 24 * time.Hour) }))
	if err := later.ProcessCouponExpiryOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(t.Context(), `SELECT redemption_status FROM crm_coupon_redemptions WHERE tenant_id=$1 AND coupon_campaign_id=$2`, tenant3, campaignID).Scan(&tenant3Status); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(t.Context(), `SELECT redemption_count FROM crm_coupons WHERE coupon_campaign_id=$1`, campaignID).Scan(&couponCount); err != nil {
		t.Fatal(err)
	}
	if tenant3Status != "payment_completed" || couponCount != 1 {
		t.Fatalf("paid redemption was touched by expiry: status=%s count=%d", tenant3Status, couponCount)
	}
}

func TestCRMPhase3ScenarioB_UnifiedSendingLimit(t *testing.T) {
	env, token, tenantID, adminEmail := crmSetup(t)
	phase3SetPolicy(t, env, 1, 3, 10, 60)
	phase3ResetSendWindow(t, env)
	var adminID string
	if err := env.pool.QueryRow(t.Context(), `SELECT id::text FROM users WHERE email=$1`, adminEmail).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	leadID, campaignID, current := phase3SetupCampaign(t, env, token)
	var internalID string
	if err := env.pool.QueryRow(t.Context(), `
		INSERT INTO crm_internal_notifications (user_id, kind, title, body, status, next_attempt_at)
		VALUES ($1,'demo_click','Limited internal','Body','queued',now()-interval '1 minute') RETURNING id::text`, adminID).Scan(&internalID); err != nil {
		t.Fatal(err)
	}
	sender := &crmFakeSender{}
	crmWorker := crm.NewWorker(env.pool, crm.WithSender(sender), crm.WithBaseURL("http://localhost:5173"),
		crm.WithNow(func() time.Time { return current }))
	if err := crmWorker.ProcessOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if sender.count() != 1 {
		t.Fatalf("shared limit allowed %d CRM sends, want 1", sender.count())
	}
	var campaignLogStatus, internalStatus string
	var internalAttempts int
	if err := env.pool.QueryRow(t.Context(), `SELECT status FROM crm_email_logs WHERE campaign_id=$1 AND lead_id=$2`, campaignID, leadID).Scan(&campaignLogStatus); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(t.Context(), `SELECT status, attempts FROM crm_internal_notifications WHERE id=$1`, internalID).Scan(&internalStatus, &internalAttempts); err != nil {
		t.Fatal(err)
	}
	if campaignLogStatus != "sent" || internalStatus != "queued" || internalAttempts != 0 {
		t.Fatalf("rate-limited internal notification changed state: campaign=%s internal=%s attempts=%d", campaignLogStatus, internalStatus, internalAttempts)
	}
	// Same minute: still no slot, internal notification stays queued.
	if err := crmWorker.ProcessOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if sender.count() != 1 {
		t.Fatalf("limit exceeded within same window: %d sends", sender.count())
	}
	if _, err := env.pool.Exec(t.Context(), `UPDATE crm_internal_notifications SET next_attempt_at=now()-interval '1 minute' WHERE id=$1`, internalID); err != nil {
		t.Fatal(err)
	}
	phase3ResetSendWindow(t, env)
	if err := crmWorker.ProcessOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if sender.count() != 2 {
		t.Fatalf("next window did not deliver deferred CRM notification: %d sends", sender.count())
	}
	if err := env.pool.QueryRow(t.Context(), `SELECT status FROM crm_internal_notifications WHERE id=$1`, internalID).Scan(&internalStatus); err != nil {
		t.Fatal(err)
	}
	if internalStatus != "sent" {
		t.Fatalf("deferred internal notification status = %s", internalStatus)
	}

	// Customer queue and staff delivery share the same window.
	if _, err := env.pool.Exec(t.Context(), `
		INSERT INTO notification_queue
			(tenant_id, event_key, channel, recipient_type, recipient_name, destination, subject, text_body, idempotency_key)
		VALUES ($1,'order.created','email','customer','Queue Buyer','phase3-buyer@test.example','Subject','Body','phase3-queue')`, tenantID); err != nil {
		t.Fatal(err)
	}
	var notificationID string
	if err := env.pool.QueryRow(t.Context(), `
		INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, delivered_in_app)
		VALUES ($1,$2,'phase3.staff','Staff title','Staff body',false) RETURNING id::text`, tenantID, adminID).Scan(&notificationID); err != nil {
		t.Fatal(err)
	}
	var deliveryID string
	if err := env.pool.QueryRow(t.Context(), `
		INSERT INTO notification_deliveries
			(tenant_id, notification_id, recipient_user_id, channel, destination_ref, idempotency_key)
		VALUES ($1,$2,$3,'email',$4,'phase3-staff-delivery') RETURNING id::text`, tenantID, notificationID, adminID, adminEmail).Scan(&deliveryID); err != nil {
		t.Fatal(err)
	}
	phase3ResetSendWindow(t, env)
	queueSender := &fakeSender{}
	resolver := &notify.ProviderResolver{Fallback: map[string]notify.Sender{"email": queueSender}}
	if err := notifications.NewQueueWorker(env.pool, resolver, "http://localhost:5173").ProcessOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(queueSender.messages) != 1 {
		t.Fatalf("queue sent %d, want 1", len(queueSender.messages))
	}
	deliverySender := &fakeSender{}
	if err := notify.NewDeliveryWorker(env.pool, map[string]notify.Sender{"email": deliverySender}).ProcessOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(deliverySender.messages) != 0 {
		t.Fatalf("staff delivery bypassed shared window: sent %d", len(deliverySender.messages))
	}
	var deliveryStatus string
	var deliveryAttempts int
	if err := env.pool.QueryRow(t.Context(), `SELECT status, attempts FROM notification_deliveries WHERE id=$1`, deliveryID).Scan(&deliveryStatus, &deliveryAttempts); err != nil {
		t.Fatal(err)
	}
	if deliveryStatus != "queued" || deliveryAttempts != 0 {
		t.Fatalf("rate-limited delivery state status=%s attempts=%d", deliveryStatus, deliveryAttempts)
	}
	if _, err := env.pool.Exec(t.Context(), `
		INSERT INTO buyer_email_outbox (tenant_id, to_email, template_key, payload)
		VALUES ($1,'phase3-reset@test.example','buyer.password_reset','{"supplier":"Sewio","name":"Buyer","token":"t"}'::jsonb)`, tenantID); err != nil {
		t.Fatal(err)
	}
	buyerSender := &fakeSender{}
	if err := notify.NewBuyerEmailWorker(env.pool, buyerSender, "http://localhost:5173").ProcessOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(buyerSender.messages) != 0 {
		t.Fatalf("buyer email worker bypassed shared window: sent %d", len(buyerSender.messages))
	}
	if _, err := env.pool.Exec(t.Context(), `UPDATE notification_deliveries SET next_attempt_at=now()-interval '1 minute' WHERE id=$1`, deliveryID); err != nil {
		t.Fatal(err)
	}
	phase3ResetSendWindow(t, env)
	if err := notify.NewDeliveryWorker(env.pool, map[string]notify.Sender{"email": deliverySender}).ProcessOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(t.Context(), `UPDATE buyer_email_outbox SET next_attempt_at=now()-interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	phase3ResetSendWindow(t, env)
	if err := notify.NewBuyerEmailWorker(env.pool, buyerSender, "http://localhost:5173").ProcessOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(deliverySender.messages) != 1 || len(buyerSender.messages) != 1 {
		t.Fatalf("next window send failed delivery=%d buyer=%d", len(deliverySender.messages), len(buyerSender.messages))
	}
}

func TestCRMPhase3ScenarioA_LifecycleRetryWebhookAndInternalNotification(t *testing.T) {
	env, token, _, _ := crmSetup(t)
	phase3ResetSendWindow(t, env)
	leadID, campaignID, current := phase3SetupCampaign(t, env, token)
	sender := &phase3FlakySender{failCount: 1}
	worker := crm.NewWorker(env.pool, crm.WithSender(sender), crm.WithBaseURL("http://localhost:5173"),
		crm.WithNow(func() time.Time { return current }))
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	var logID, logStatus, deliveryStatus, providerID string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT id::text, status, delivery_status, COALESCE(provider_message_id,'')
		FROM crm_email_logs WHERE campaign_id=$1 AND lead_id=$2`, campaignID, leadID).Scan(&logID, &logStatus, &deliveryStatus, &providerID); err != nil {
		t.Fatal(err)
	}
	if logStatus != "failed" || deliveryStatus != "failed" {
		t.Fatalf("first campaign send should fail: status=%s delivery=%s", logStatus, deliveryStatus)
	}
	if _, err := env.pool.Exec(t.Context(), `UPDATE crm_campaign_recipients SET next_send_at=$1 WHERE campaign_id=$2 AND lead_id=$3`,
		current.Add(-time.Second), campaignID, leadID); err != nil {
		t.Fatal(err)
	}
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(t.Context(), `
		SELECT status, delivery_status, COALESCE(provider_message_id,'')
		FROM crm_email_logs WHERE id=$1`, logID).Scan(&logStatus, &deliveryStatus, &providerID); err != nil {
		t.Fatal(err)
	}
	if logStatus != "sent" || deliveryStatus != "accepted" || providerID == "" {
		t.Fatalf("campaign retry not accepted: status=%s delivery=%s provider=%s", logStatus, deliveryStatus, providerID)
	}
	// Provider-confirmed delivery via authenticated basic webhook.
	eventTime := time.Now().UTC().Format(time.RFC3339)
	deliveredPayload := `{"events":[{"type":"delivered","event_id":"scenario-a-delivered","message_id":"` + providerID + `","timestamp":"` + eventTime + `"}]}`
	resp, body := crmBasicWebhook(t, env, deliveredPayload, "mailjet", env.cfg.CRMEmailWebhookSecret, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"processed":1`) {
		t.Fatalf("delivery webhook: %d %s", resp.StatusCode, body)
	}
	if err := env.pool.QueryRow(t.Context(), `SELECT delivery_status FROM crm_email_logs WHERE id=$1`, logID).Scan(&deliveryStatus); err != nil {
		t.Fatal(err)
	}
	if deliveryStatus != "delivered" {
		t.Fatalf("delivery status = %s, want delivered", deliveryStatus)
	}
	// Tracking pixel and click redirect, then demo click creates internal notification.
	var trackingToken string
	if err := env.pool.QueryRow(t.Context(), `SELECT tracking_token FROM crm_email_logs WHERE id=$1`, logID).Scan(&trackingToken); err != nil {
		t.Fatal(err)
	}
	resp, _ = crmGetNoRedirect(t, env, "/api/v1/public/crm/track/open/"+trackingToken+".gif", "Mozilla/5.0 Chrome/120")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("open pixel status = %d", resp.StatusCode)
	}
	var demoToken string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT token FROM crm_email_tracking_links WHERE email_log_id=$1 AND original_url LIKE '%/demo%' ORDER BY created_at LIMIT 1`, logID).Scan(&demoToken); err != nil {
		t.Fatal(err)
	}
	resp, _ = crmGetNoRedirect(t, env, "/api/v1/public/crm/track/click/"+demoToken, "Mozilla/5.0 Chrome/120")
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("demo click status = %d", resp.StatusCode)
	}
	var internalID string
	if err := env.pool.QueryRow(t.Context(), `SELECT id::text FROM crm_internal_notifications WHERE lead_id=$1 AND kind='demo_click'`, leadID).Scan(&internalID); err != nil {
		t.Fatalf("demo internal notification: %v", err)
	}
	retrySender := &phase3FlakySender{failCount: 1}
	retryWorker := crm.NewWorker(env.pool, crm.WithSender(retrySender), crm.WithBaseURL("http://localhost:5173"),
		crm.WithNow(func() time.Time { return current }))
	if err := retryWorker.ProcessInternalNotificationsOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(t.Context(), `UPDATE crm_internal_notifications SET next_attempt_at=now()-interval '1 minute' WHERE id=$1`, internalID); err != nil {
		t.Fatal(err)
	}
	if err := retryWorker.ProcessInternalNotificationsOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	var internalStatus string
	var internalAttempts int
	if err := env.pool.QueryRow(t.Context(), `SELECT status, attempts FROM crm_internal_notifications WHERE id=$1`, internalID).Scan(&internalStatus, &internalAttempts); err != nil {
		t.Fatal(err)
	}
	if internalStatus != "sent" || internalAttempts != 2 {
		t.Fatalf("internal notification scenario state status=%s attempts=%d", internalStatus, internalAttempts)
	}
}

func TestCRMPhase3ScenarioC_WebhookSecurityIdempotencyAndMetrics(t *testing.T) {
	env, token, _, _ := crmSetup(t)
	phase3ResetSendWindow(t, env)
	_, _, logID := phase2SendCampaign(t, env, token, &crmFakeSender{})
	var providerID string
	if err := env.pool.QueryRow(t.Context(), `SELECT provider_message_id FROM crm_email_logs WHERE id=$1`, logID).Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	eventTime := time.Now().UTC().Format(time.RFC3339)
	payload := `{"events":[{"type":"delivered","event_id":"scenario-c-del","message_id":"` + providerID + `","timestamp":"` + eventTime + `"}]}`
	resp, _ := crmBasicWebhook(t, env, payload, "mailjet", "wrong-secret", "scenario-c-authfail")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid basic auth status = %d", resp.StatusCode)
	}
	resp, body := crmBasicWebhook(t, env, payload, "mailjet", env.cfg.CRMEmailWebhookSecret, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"processed":1`) {
		t.Fatalf("valid delivered webhook: %d %s", resp.StatusCode, body)
	}
	// Same event ID in a different body (retry/batch) dedupes at event level.
	retryPayload := `{"events":[{"type":"delivered","event_id":"scenario-c-del","message_id":"` + providerID + `","timestamp":"` + eventTime + `","response":"retry"}]}`
	resp, body = crmBasicWebhook(t, env, retryPayload, "mailjet", env.cfg.CRMEmailWebhookSecret, "scenario-c-retry")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"duplicates":1`) {
		t.Fatalf("duplicate event id not deduped: %d %s", resp.StatusCode, body)
	}
	// Delayed/out-of-order bounce cannot regress provider-confirmed delivered.
	lateBounce := `{"event":"bounce","event_id":"scenario-c-bounce","MessageID":"` + providerID + `","hard_bounce":true,"error":"550 late bounce","time":` + strconv.FormatInt(time.Now().Unix(), 10) + `}`
	resp, body = crmBasicWebhook(t, env, lateBounce, "mailjet", env.cfg.CRMEmailWebhookSecret, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"processed":1`) {
		t.Fatalf("late bounce webhook: %d %s", resp.StatusCode, body)
	}
	var deliveryStatus string
	if err := env.pool.QueryRow(t.Context(), `SELECT delivery_status FROM crm_email_logs WHERE id=$1`, logID).Scan(&deliveryStatus); err != nil {
		t.Fatal(err)
	}
	if deliveryStatus != "delivered" {
		t.Fatalf("delivery regressed to %s", deliveryStatus)
	}
	resp, metricsBody := env.do(t, http.MethodGet, "/metrics", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("metrics status = %d", resp.StatusCode)
	}
	for _, want := range []string{
		"sewio_crm_webhook_auth_failures_total",
		"sewio_crm_webhook_requests_total",
		"sewio_crm_webhook_events_total",
	} {
		if !strings.Contains(string(metricsBody), want) {
			t.Fatalf("metrics missing %s", want)
		}
	}
}

func TestCRMPhase3ScenarioE_TrackingRateLimitMetricsAndWorkerCorrelation(t *testing.T) {
	oldIP, oldTok := trackingIPLimitPerMinute, trackingTokenLimitPerMinute
	trackingIPLimitPerMinute, trackingTokenLimitPerMinute = 2, 100
	defer func() { trackingIPLimitPerMinute, trackingTokenLimitPerMinute = oldIP, oldTok }()
	env, _, tenantID, _ := crmSetup(t)
	// Direct tracking log is enough for the public pixel endpoint.
	if _, err := env.pool.Exec(t.Context(), `
		INSERT INTO crm_email_logs (to_email, subject, body, status, delivery_status, idempotency_key, tracking_token, open_tracking_enabled)
		VALUES ('pixel@test.example','Pixel','Body','sent','accepted','phase3-pixel-log','phase3-pixel-token',true)`); err != nil {
		t.Fatal(err)
	}
	statuses := []int{}
	for i := 0; i < 3; i++ {
		resp, _ := crmGetNoRedirect(t, env, "/api/v1/public/crm/track/open/phase3-pixel-token.gif", "Mozilla/5.0 Chrome/120")
		statuses = append(statuses, resp.StatusCode)
	}
	if statuses[0] != http.StatusOK || statuses[1] != http.StatusOK || statuses[2] != http.StatusTooManyRequests {
		t.Fatalf("tracking rate limit statuses = %v, want 200,200,429", statuses)
	}
	// Metrics endpoint exposes tracking limit and worker/queue metrics.
	if _, err := env.pool.Exec(t.Context(), `
		INSERT INTO notification_queue
			(tenant_id, event_key, channel, recipient_type, recipient_name, destination, subject, text_body, idempotency_key)
		VALUES ($1,'order.created','email','customer','Corr Buyer','phase3-corr@test.example','Subject','Body','phase3-corr-queue')`, tenantID); err != nil {
		t.Fatal(err)
	}
	phase3ResetSendWindow(t, env)
	var logBuf bytes.Buffer
	oldLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	defer slog.SetDefault(oldLogger)
	sender := &fakeSender{}
	resolver := &notify.ProviderResolver{Fallback: map[string]notify.Sender{"email": sender}}
	if err := notifications.NewQueueWorker(env.pool, resolver, "http://localhost:5173").ProcessOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(sender.messages) != 1 {
		t.Fatalf("queue send count = %d", len(sender.messages))
	}
	logText := logBuf.String()
	if !strings.Contains(logText, `"correlation_id"`) || !strings.Contains(logText, `"worker":"notification_queue"`) {
		t.Fatalf("worker logs missing correlation/worker fields: %s", logText)
	}
	resp, metricsBody := env.do(t, http.MethodGet, "/metrics", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("metrics status = %d", resp.StatusCode)
	}
	for _, want := range []string{
		"sewio_tracking_rate_limited_total",
		"sewio_notification_queue_depth",
		"sewio_notification_queue_attempts_total",
	} {
		if !strings.Contains(string(metricsBody), want) {
			t.Fatalf("metrics missing %s", want)
		}
	}
	// Per-token bucket is enforced independently of the per-IP bucket.
	trackingIPLimitPerMinute, trackingTokenLimitPerMinute = 100, 1
	env2, _, _, _ := crmSetup(t)
	if _, err := env2.pool.Exec(t.Context(), `
		INSERT INTO crm_email_logs (to_email, subject, body, status, delivery_status, idempotency_key, tracking_token, open_tracking_enabled)
		VALUES ('pixel2@test.example','Pixel2','Body','sent','accepted','phase3-pixel-log2','phase3-pixel-token2',true)`); err != nil {
		t.Fatal(err)
	}
	first, _ := crmGetNoRedirect(t, env2, "/api/v1/public/crm/track/open/phase3-pixel-token2.gif", "Mozilla/5.0 Chrome/120")
	second, _ := crmGetNoRedirect(t, env2, "/api/v1/public/crm/track/open/phase3-pixel-token2.gif", "Mozilla/5.0 Chrome/120")
	if first.StatusCode != http.StatusOK || second.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("token rate limit statuses = %d,%d", first.StatusCode, second.StatusCode)
	}
	_, tokenMetrics := env2.do(t, http.MethodGet, "/metrics", "", nil)
	if !strings.Contains(string(tokenMetrics), `sewio_tracking_rate_limited_total{scope="token"}`) {
		t.Fatalf("token rate limit metric missing: %s", tokenMetrics)
	}
}
