package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/integrations"
)

type remediationSnapshot struct {
	Checkouts               map[string]string
	Attempts                map[string]string
	Redemptions             map[string]string
	Payments                map[string]string
	CouponRedemptionCount   int
	CouponRedeemedCount     int
	CouponMaxRedemptions    int
	ActiveRedemptions       int
	PaidInvoices            int
	InvoicesByCheckout      map[string]int
	PaidCheckouts           int
	ActivationEvents        int
	SubscriptionStatus      string
	SubscriptionPlanID      string
	SubscriptionPeriodStart string
	SubscriptionPeriodEnd   string
	SubscriptionProviderSub string
	Reconciliations         int
	OpenReconciliations     int
	ReconciliationReasons   map[string]int
	PaymentAuditEvents      int
}

func remediationCreateCouponCampaign(t *testing.T, env *testEnv, adminToken, name, code string, maxRedemptions, maxPerCustomer int) string {
	t.Helper()
	expires := time.Now().AddDate(0, 1, 0).Format("2006-01-02")
	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/crm/coupon-campaigns", adminToken, map[string]any{
		"name": name, "mode": "shared", "shared_code": code,
		"discount_type": "percentage", "discount_value": "10", "expires_at": expires,
		"max_redemptions": maxRedemptions, "max_redemptions_per_customer": maxPerCustomer,
		"new_customers_eligible": true, "existing_customers_eligible": true,
		"discount_duration": "one_time", "status": "active",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create coupon campaign: %d %s", resp.StatusCode, body)
	}
	return dataMap(t, body)["id"].(string)
}

func remediationRegister(t *testing.T, env *testEnv, email, business, coupon string) (token, tenantID, userID string) {
	t.Helper()
	payload := map[string]any{
		"email": email, "password": "SuperSecret123", "display_name": "Remediation Buyer",
		"business_name": business,
	}
	if coupon != "" {
		payload["coupon_code"] = coupon
	}
	resp, body := env.do(t, http.MethodPost, "/api/v1/auth/register", "", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register %s: %d %s", email, resp.StatusCode, body)
	}
	var out authBody
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out.Data.SessionToken, out.Data.ActiveTenant.ID, out.Data.User.ID
}

func remediationPlanID(t *testing.T, env *testEnv, code string) string {
	t.Helper()
	var id string
	if err := env.pool.QueryRow(t.Context(), `SELECT id::text FROM plans WHERE code=$1`, code).Scan(&id); err != nil {
		t.Fatalf("plan %s: %v", code, err)
	}
	return id
}

func remediationCreateCheckout(t *testing.T, env *testEnv, tenantID, userID, planID, couponCode string) subscriptionCheckoutPricing {
	t.Helper()
	api := &API{pool: env.pool}
	pricing, err := api.createSubscriptionCheckout(t.Context(), tenantID, userID, planID, couponCode)
	if err != nil {
		t.Fatalf("create checkout (coupon=%q): %v", couponCode, err)
	}
	return pricing
}

func remediationInsertAttempt(t *testing.T, env *testEnv, tenantID, checkoutID, orderID string, amount decimal.Decimal) string {
	t.Helper()
	var attemptID string
	if err := env.pool.QueryRow(t.Context(), `
		INSERT INTO payment_attempts
			(tenant_id, subscription_checkout_id, provider, provider_order_id, amount, currency, status)
		VALUES ($1,$2,'razorpay',$3,$4,'INR','created') RETURNING id::text`,
		tenantID, checkoutID, orderID, amount.StringFixed(4)).Scan(&attemptID); err != nil {
		t.Fatalf("insert attempt: %v", err)
	}
	return attemptID
}

func remediationConfigureRazorpay(t *testing.T, env *testEnv, adminToken, webhookSecret string) {
	t.Helper()
	resp, body := env.do(t, http.MethodPut, "/api/v1/platform/payments/razorpay", adminToken, map[string]any{
		"enabled": true, "key_id": "rzp_test_remediation", "key_secret": "remediation-secret",
		"webhook_secret": webhookSecret,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("configure razorpay: %d %s", resp.StatusCode, body)
	}
}

func remediationExpire(t *testing.T, env *testEnv, future time.Time) {
	t.Helper()
	worker := crm.NewWorker(env.pool, crm.WithNow(func() time.Time { return future }))
	if err := worker.ProcessCouponExpiryOnce(t.Context()); err != nil {
		t.Fatalf("expire worker: %v", err)
	}
}

func remediationWebhookRaw(serverURL, secret, event, orderID, status string) (int, string, error) {
	payload := []byte(fmt.Sprintf(`{"event":%q,"payload":{"payment_link":{"entity":{"id":%q,"status":%q}}}}`, event, orderID, status))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	sig := hex.EncodeToString(mac.Sum(nil))
	req, err := http.NewRequest(http.MethodPost, serverURL+"/api/v1/webhooks/payments/razorpay", bytes.NewReader(payload))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Razorpay-Signature", sig)
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), nil
}

func remediationWebhook(t *testing.T, env *testEnv, secret, event, orderID, status string) (int, string) {
	t.Helper()
	code, body, err := remediationWebhookRaw(env.server.URL, secret, event, orderID, status)
	if err != nil {
		t.Fatalf("payment webhook: %v", err)
	}
	return code, body
}

func remediationSnapshotState(t *testing.T, env *testEnv, tenantID, couponCode string) remediationSnapshot {
	t.Helper()
	ctx := t.Context()
	s := remediationSnapshot{
		Checkouts: map[string]string{}, Attempts: map[string]string{},
		Redemptions: map[string]string{}, Payments: map[string]string{},
		InvoicesByCheckout: map[string]int{}, ReconciliationReasons: map[string]int{},
	}
	rows, err := env.pool.Query(ctx, `SELECT id::text, status FROM subscription_checkouts WHERE tenant_id=$1`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id, status string
		if err := rows.Scan(&id, &status); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		s.Checkouts[id] = status
		if status == checkoutStatusPaid {
			s.PaidCheckouts++
		}
	}
	rows.Close()
	rows, err = env.pool.Query(ctx, `
		SELECT a.id::text, a.status FROM payment_attempts a
		JOIN subscription_checkouts sc ON sc.id=a.subscription_checkout_id
		WHERE sc.tenant_id=$1`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id, status string
		if err := rows.Scan(&id, &status); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		s.Attempts[id] = status
	}
	rows.Close()
	rows, err = env.pool.Query(ctx, `
		SELECT COALESCE(r.subscription_checkout_id::text,'unbound'), r.redemption_status, r.payment_status
		FROM crm_coupon_redemptions r
		JOIN crm_coupons c ON c.id=r.coupon_id
		WHERE c.code=$1 AND ($2='' OR r.tenant_id=$2::uuid)`, couponCode, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var key, redStatus, payStatus string
		if err := rows.Scan(&key, &redStatus, &payStatus); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		s.Redemptions[key] = redStatus
		s.Payments[key] = payStatus
	}
	rows.Close()
	if err := env.pool.QueryRow(ctx, `SELECT redemption_count, redeemed_count FROM crm_coupons WHERE code=$1`, couponCode).
		Scan(&s.CouponRedemptionCount, &s.CouponRedeemedCount); err != nil {
		t.Fatal(err)
	}
	_ = env.pool.QueryRow(ctx, `
		SELECT COALESCE(cc.max_redemptions,0) FROM crm_coupons c
		JOIN crm_coupon_campaigns cc ON cc.id=c.coupon_campaign_id WHERE c.code=$1`, couponCode).
		Scan(&s.CouponMaxRedemptions)
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM crm_coupon_redemptions r JOIN crm_coupons c ON c.id=r.coupon_id
		WHERE c.code=$1 AND r.redemption_status IN ('applied','redeemed','payment_completed')`, couponCode).
		Scan(&s.ActiveRedemptions); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM subscription_invoices WHERE tenant_id=$1`, tenantID).Scan(&s.PaidInvoices); err != nil {
		t.Fatal(err)
	}
	rows, err = env.pool.Query(ctx, `
		SELECT COALESCE(checkout_id::text,'unbound'), count(*) FROM subscription_invoices
		WHERE tenant_id=$1 GROUP BY checkout_id`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var key string
		var count int
		if err := rows.Scan(&key, &count); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		s.InvoicesByCheckout[key] = count
	}
	rows.Close()
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM subscription_events WHERE tenant_id=$1 AND event_type='checkout_paid'`, tenantID).
		Scan(&s.ActivationEvents); err != nil {
		t.Fatal(err)
	}
	_ = env.pool.QueryRow(ctx, `
		SELECT status, plan_id::text, COALESCE(period_start::text,''), COALESCE(period_end::text,''),
		       COALESCE(provider_subscription_id,'')
		FROM subscriptions WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 1`, tenantID).
		Scan(&s.SubscriptionStatus, &s.SubscriptionPlanID, &s.SubscriptionPeriodStart,
			&s.SubscriptionPeriodEnd, &s.SubscriptionProviderSub)
	_ = env.pool.QueryRow(ctx, `SELECT count(*) FROM payment_reconciliations WHERE tenant_id=$1`, tenantID).Scan(&s.Reconciliations)
	_ = env.pool.QueryRow(ctx, `
		SELECT count(*) FROM payment_reconciliations WHERE tenant_id=$1 AND status='open'`, tenantID).Scan(&s.OpenReconciliations)
	rows, err = env.pool.Query(ctx, `
		SELECT reason, count(*) FROM payment_reconciliations WHERE tenant_id=$1 GROUP BY reason`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var reason string
		var count int
		if err := rows.Scan(&reason, &count); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		s.ReconciliationReasons[reason] = count
	}
	rows.Close()
	_ = env.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action LIKE 'payment.%'`, tenantID).Scan(&s.PaymentAuditEvents)
	return s
}

func remediationAssertQuota(t *testing.T, s remediationSnapshot) {
	t.Helper()
	if s.CouponMaxRedemptions > 0 && s.CouponRedemptionCount > s.CouponMaxRedemptions {
		t.Fatalf("coupon redemption_count %d exceeds max %d: %+v", s.CouponRedemptionCount, s.CouponMaxRedemptions, s)
	}
	if s.ActiveRedemptions > s.CouponMaxRedemptions && s.CouponMaxRedemptions > 0 {
		t.Fatalf("active redemptions %d exceed max %d: %+v", s.ActiveRedemptions, s.CouponMaxRedemptions, s)
	}
}

func remediationValidationCode(err error) string {
	var verr *validationError
	if !errors.As(err, &verr) {
		return ""
	}
	if len(verr.Fields) == 0 {
		return ""
	}
	return verr.Fields[0].Code
}

func remediationSetupCase(t *testing.T, code string, maxRedemptions, maxPerCustomer int) (*testEnv, string, string, string, string, string) {
	t.Helper()
	env, adminToken, _, _ := crmSetup(t)
	campaignID := remediationCreateCouponCampaign(t, env, adminToken, "Remediation "+code, code, maxRedemptions, maxPerCustomer)
	token, tenantID, userID := remediationRegister(t, env, strings.ToLower(code)+"-buyer@test.example", "Remediation Buyer Works", code)
	remediationConfigureRazorpay(t, env, adminToken, "remediation-webhook-secret")
	return env, adminToken, campaignID, token, tenantID, userID
}

func TestRemediationLatePaymentScenarios(t *testing.T) {
	const secret = "remediation-webhook-secret"
	starterPlan := func(env *testEnv) string { return remediationPlanID(t, env, "starter") }

	t.Run("A_OldExpiresSameCustomerReappliesOldPays", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "REMA", 1, 1)
		planID := starterPlan(env)
		old := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMA")
		oldAttempt := remediationInsertAttempt(t, env, tenantID, old.ID, "plink_rema_old", old.TotalAmount)
		remediationExpire(t, env, time.Now().Add(48*time.Hour))
		s := remediationSnapshotState(t, env, tenantID, "REMA")
		if s.Checkouts[old.ID] != checkoutStatusExpired || s.Attempts[oldAttempt] != "expired" ||
			s.Redemptions[old.ID] != "expired" || s.CouponRedemptionCount != 0 || s.ActiveRedemptions != 0 {
			t.Fatalf("expiry state wrong: %+v", s)
		}
		fresh := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMA")
		freshAttempt := remediationInsertAttempt(t, env, tenantID, fresh.ID, "plink_rema_new", fresh.TotalAmount)
		s = remediationSnapshotState(t, env, tenantID, "REMA")
		if s.Checkouts[fresh.ID] != checkoutStatusPending || s.Redemptions[fresh.ID] != "applied" ||
			s.CouponRedemptionCount != 1 || s.ActiveRedemptions != 1 || s.PaidInvoices != 0 {
			t.Fatalf("reapplication state wrong: %+v", s)
		}
		code, body := remediationWebhook(t, env, secret, "payment_link.paid", "plink_rema_old", "paid")
		if code != http.StatusOK {
			t.Fatalf("old late payment webhook: %d %s", code, body)
		}
		s = remediationSnapshotState(t, env, tenantID, "REMA")
		remediationAssertQuota(t, s)
		if s.Checkouts[old.ID] != checkoutStatusReconciliationRequired || s.Attempts[oldAttempt] != "reconciliation_required" ||
			s.Redemptions[old.ID] != "expired" || s.Checkouts[fresh.ID] != checkoutStatusPending ||
			s.Attempts[freshAttempt] != "created" || s.CouponRedemptionCount != 1 || s.CouponRedeemedCount != 0 ||
			s.PaidInvoices != 0 || s.ActivationEvents != 0 || s.Reconciliations != 1 || s.OpenReconciliations != 1 ||
			s.PaymentAuditEvents == 0 {
			t.Fatalf("late obsolete payment state wrong: %+v", s)
		}
		if s.SubscriptionStatus == "active" {
			t.Fatalf("obsolete payment activated subscription: %+v", s)
		}
	})

	t.Run("B_OldExpiresNewCheckoutBothPaymentsSucceed", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "REMB", 1, 1)
		planID := starterPlan(env)
		old := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMB")
		oldAttempt := remediationInsertAttempt(t, env, tenantID, old.ID, "plink_remb_old", old.TotalAmount)
		remediationExpire(t, env, time.Now().Add(48*time.Hour))
		fresh := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMB")
		freshAttempt := remediationInsertAttempt(t, env, tenantID, fresh.ID, "plink_remb_new", fresh.TotalAmount)
		code, body := remediationWebhook(t, env, secret, "payment_link.paid", "plink_remb_old", "paid")
		if code != http.StatusOK {
			t.Fatalf("old payment: %d %s", code, body)
		}
		code, body = remediationWebhook(t, env, secret, "payment_link.paid", "plink_remb_new", "paid")
		if code != http.StatusOK {
			t.Fatalf("new payment: %d %s", code, body)
		}
		s := remediationSnapshotState(t, env, tenantID, "REMB")
		remediationAssertQuota(t, s)
		if s.Checkouts[old.ID] != checkoutStatusReconciliationRequired || s.Attempts[oldAttempt] != "reconciliation_required" ||
			s.Checkouts[fresh.ID] != checkoutStatusPaid || s.Attempts[freshAttempt] != "paid" ||
			s.Redemptions[old.ID] != "expired" || s.Redemptions[fresh.ID] != "payment_completed" ||
			s.Payments[fresh.ID] != "paid" || s.CouponRedemptionCount != 1 || s.CouponRedeemedCount != 1 ||
			s.ActiveRedemptions != 1 || s.PaidInvoices != 1 || s.InvoicesByCheckout[fresh.ID] != 1 ||
			s.InvoicesByCheckout[old.ID] != 0 || s.PaidCheckouts != 1 || s.ActivationEvents != 1 ||
			s.Reconciliations != 1 || s.SubscriptionStatus != "active" {
			t.Fatalf("old+new payment state wrong: %+v", s)
		}
	})

	t.Run("C_OldPaymentAfterNewerSubscriptionPaid", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "REMC", 1, 1)
		planID := starterPlan(env)
		old := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMC")
		oldAttempt := remediationInsertAttempt(t, env, tenantID, old.ID, "plink_remc_old", old.TotalAmount)
		remediationExpire(t, env, time.Now().Add(48*time.Hour))
		fresh := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMC")
		remediationInsertAttempt(t, env, tenantID, fresh.ID, "plink_remc_new", fresh.TotalAmount)
		code, body := remediationWebhook(t, env, secret, "payment_link.paid", "plink_remc_new", "paid")
		if code != http.StatusOK {
			t.Fatalf("new payment: %d %s", code, body)
		}
		before := remediationSnapshotState(t, env, tenantID, "REMC")
		code, body = remediationWebhook(t, env, secret, "payment_link.paid", "plink_remc_old", "paid")
		if code != http.StatusOK {
			t.Fatalf("old payment after newer activation: %d %s", code, body)
		}
		after := remediationSnapshotState(t, env, tenantID, "REMC")
		remediationAssertQuota(t, after)
		if after.Checkouts[old.ID] != checkoutStatusReconciliationRequired || after.Attempts[oldAttempt] != "reconciliation_required" ||
			after.SubscriptionStatus != before.SubscriptionStatus || after.SubscriptionPlanID != before.SubscriptionPlanID ||
			after.SubscriptionPeriodStart != before.SubscriptionPeriodStart || after.SubscriptionPeriodEnd != before.SubscriptionPeriodEnd ||
			after.SubscriptionProviderSub != before.SubscriptionProviderSub || after.PaidInvoices != 1 ||
			after.ActivationEvents != 1 || after.CouponRedemptionCount != 1 || after.CouponRedeemedCount != 1 ||
			after.PaidCheckouts != 1 || after.Reconciliations != 1 {
			t.Fatalf("late old payment overwrote newer subscription state: before=%+v after=%+v", before, after)
		}
	})

	t.Run("D_DuplicatePaidWebhookForOldCheckout", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "REMD", 1, 1)
		planID := starterPlan(env)
		old := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMD")
		oldAttempt := remediationInsertAttempt(t, env, tenantID, old.ID, "plink_remd_old", old.TotalAmount)
		remediationExpire(t, env, time.Now().Add(48*time.Hour))
		for i := 0; i < 2; i++ {
			code, body := remediationWebhook(t, env, secret, "payment_link.paid", "plink_remd_old", "paid")
			if code != http.StatusOK {
				t.Fatalf("duplicate old paid webhook %d: %d %s", i, code, body)
			}
		}
		s := remediationSnapshotState(t, env, tenantID, "REMD")
		remediationAssertQuota(t, s)
		if s.Checkouts[old.ID] != checkoutStatusReconciliationRequired || s.Attempts[oldAttempt] != "reconciliation_required" ||
			s.Redemptions[old.ID] != "expired" || s.CouponRedemptionCount != 0 || s.CouponRedeemedCount != 0 ||
			s.PaidInvoices != 0 || s.ActivationEvents != 0 || s.PaidCheckouts != 0 ||
			s.Reconciliations != 1 || s.OpenReconciliations != 1 {
			t.Fatalf("duplicate old paid webhook state wrong: %+v", s)
		}
	})

	t.Run("E_DuplicatePaidWebhookForNewCheckout", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "REME", 1, 1)
		planID := starterPlan(env)
		checkout := remediationCreateCheckout(t, env, tenantID, userID, planID, "REME")
		attempt := remediationInsertAttempt(t, env, tenantID, checkout.ID, "plink_reme", checkout.TotalAmount)
		code, body := remediationWebhook(t, env, secret, "payment_link.paid", "plink_reme", "paid")
		if code != http.StatusOK {
			t.Fatalf("first payment: %d %s", code, body)
		}
		before := remediationSnapshotState(t, env, tenantID, "REME")
		code, body = remediationWebhook(t, env, secret, "payment_link.paid", "plink_reme", "paid")
		if code != http.StatusOK {
			t.Fatalf("duplicate payment: %d %s", code, body)
		}
		after := remediationSnapshotState(t, env, tenantID, "REME")
		if before.Checkouts[checkout.ID] != checkoutStatusPaid || before.Attempts[attempt] != "paid" ||
			before.Redemptions[checkout.ID] != "payment_completed" || before.CouponRedemptionCount != 1 ||
			before.CouponRedeemedCount != 1 || before.PaidInvoices != 1 || before.ActivationEvents != 1 {
			t.Fatalf("first payment state wrong: %+v", before)
		}
		if !reflect.DeepEqual(after, before) {
			t.Fatalf("duplicate paid webhook changed state: before=%+v after=%+v", before, after)
		}
	})

	t.Run("F_TwoPendingCheckoutsRaceToActivate", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "REMF", 2, 2)
		planID := starterPlan(env)
		first := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMF")
		firstAttempt := remediationInsertAttempt(t, env, tenantID, first.ID, "plink_remf_1", first.TotalAmount)
		second := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMF")
		secondAttempt := remediationInsertAttempt(t, env, tenantID, second.ID, "plink_remf_2", second.TotalAmount)
		var wg sync.WaitGroup
		results := make([][2]any, 2)
		for i, order := range []string{"plink_remf_1", "plink_remf_2"} {
			wg.Add(1)
			go func(i int, order string) {
				defer wg.Done()
				code, body, err := remediationWebhookRaw(env.server.URL, secret, "payment_link.paid", order, "paid")
				results[i] = [2]any{code, fmt.Sprint(body, err)}
			}(i, order)
		}
		wg.Wait()
		for i, res := range results {
			if res[0] != http.StatusOK {
				t.Fatalf("race webhook %d failed: %v", i, res)
			}
		}
		s := remediationSnapshotState(t, env, tenantID, "REMF")
		remediationAssertQuota(t, s)
		if s.PaidCheckouts != 1 || s.PaidInvoices != 1 || s.ActivationEvents != 1 ||
			s.CouponRedeemedCount != 1 || s.CouponRedemptionCount != 1 || s.ActiveRedemptions != 1 ||
			s.Reconciliations != 1 || s.SubscriptionStatus != "active" {
			t.Fatalf("concurrent checkout activation wrong: %+v", s)
		}
		statuses := []string{s.Checkouts[first.ID], s.Checkouts[second.ID]}
		attemptStates := []string{s.Attempts[firstAttempt], s.Attempts[secondAttempt]}
		redStates := []string{s.Redemptions[first.ID], s.Redemptions[second.ID]}
		if !((statuses[0] == checkoutStatusPaid && statuses[1] == checkoutStatusReconciliationRequired) ||
			(statuses[1] == checkoutStatusPaid && statuses[0] == checkoutStatusReconciliationRequired)) {
			t.Fatalf("checkout status race set wrong: %v", statuses)
		}
		if !((attemptStates[0] == "paid" && attemptStates[1] == "reconciliation_required") ||
			(attemptStates[1] == "paid" && attemptStates[0] == "reconciliation_required")) {
			t.Fatalf("attempt status race set wrong: %v", attemptStates)
		}
		for i := range redStates {
			if redStates[i] != "payment_completed" && redStates[i] != "cancelled" {
				t.Fatalf("redemption race state wrong: %v", redStates)
			}
		}
	})

	t.Run("G_TwoConcurrentLatePaymentWebhooks", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "REMG", 2, 2)
		planID := starterPlan(env)
		first := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMG")
		firstAttempt := remediationInsertAttempt(t, env, tenantID, first.ID, "plink_remg_1", first.TotalAmount)
		second := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMG")
		secondAttempt := remediationInsertAttempt(t, env, tenantID, second.ID, "plink_remg_2", second.TotalAmount)
		remediationExpire(t, env, time.Now().Add(48*time.Hour))
		var wg sync.WaitGroup
		results := make([][2]any, 2)
		for i, order := range []string{"plink_remg_1", "plink_remg_2"} {
			wg.Add(1)
			go func(i int, order string) {
				defer wg.Done()
				code, body, err := remediationWebhookRaw(env.server.URL, secret, "payment_link.paid", order, "paid")
				results[i] = [2]any{code, fmt.Sprint(body, err)}
			}(i, order)
		}
		wg.Wait()
		for i, res := range results {
			if res[0] != http.StatusOK {
				t.Fatalf("late payment race webhook %d failed: %v", i, res)
			}
		}
		s := remediationSnapshotState(t, env, tenantID, "REMG")
		remediationAssertQuota(t, s)
		if s.Checkouts[first.ID] != checkoutStatusReconciliationRequired || s.Checkouts[second.ID] != checkoutStatusReconciliationRequired ||
			s.Attempts[firstAttempt] != "reconciliation_required" || s.Attempts[secondAttempt] != "reconciliation_required" ||
			s.CouponRedemptionCount != 0 || s.CouponRedeemedCount != 0 || s.ActiveRedemptions != 0 ||
			s.PaidInvoices != 0 || s.ActivationEvents != 0 || s.PaidCheckouts != 0 ||
			s.Reconciliations != 2 || s.OpenReconciliations != 2 {
			t.Fatalf("concurrent late payments state wrong: %+v", s)
		}
	})

	t.Run("H_QuotaOneExpiredRedemptionThenAnotherApplication", func(t *testing.T) {
		env, adminToken, _, _, firstTenant, firstUser := remediationSetupCase(t, "REMH", 1, 1)
		planID := starterPlan(env)
		old := remediationCreateCheckout(t, env, firstTenant, firstUser, planID, "REMH")
		oldAttempt := remediationInsertAttempt(t, env, firstTenant, old.ID, "plink_remh_old", old.TotalAmount)
		remediationExpire(t, env, time.Now().Add(48*time.Hour))
		_ = adminToken
		_, secondTenant, secondUser := remediationRegister(t, env, "remh-second@test.example", "Remediation Second", "REMH")
		fresh := remediationCreateCheckout(t, env, secondTenant, secondUser, planID, "REMH")
		freshAttempt := remediationInsertAttempt(t, env, secondTenant, fresh.ID, "plink_remh_new", fresh.TotalAmount)
		s := remediationSnapshotState(t, env, firstTenant, "REMH")
		remediationAssertQuota(t, s)
		if s.Checkouts[old.ID] != checkoutStatusExpired || s.Redemptions[old.ID] != "expired" ||
			s.CouponRedemptionCount != 1 || s.ActiveRedemptions != 1 {
			t.Fatalf("quota release/new application state wrong: %+v", s)
		}
		code, body := remediationWebhook(t, env, secret, "payment_link.paid", "plink_remh_old", "paid")
		if code != http.StatusOK {
			t.Fatalf("old late payment: %d %s", code, body)
		}
		code, body = remediationWebhook(t, env, secret, "payment_link.paid", "plink_remh_new", "paid")
		if code != http.StatusOK {
			t.Fatalf("new payment: %d %s", code, body)
		}
		firstState := remediationSnapshotState(t, env, firstTenant, "REMH")
		secondState := remediationSnapshotState(t, env, secondTenant, "REMH")
		remediationAssertQuota(t, firstState)
		remediationAssertQuota(t, secondState)
		if firstState.Checkouts[old.ID] != checkoutStatusReconciliationRequired || firstState.Attempts[oldAttempt] != "reconciliation_required" ||
			firstState.Redemptions[old.ID] != "expired" || firstState.PaidInvoices != 0 || firstState.ActivationEvents != 0 {
			t.Fatalf("old payment consumed quota/activated: %+v", firstState)
		}
		if firstState.Reconciliations != 1 || firstState.OpenReconciliations != 1 {
			t.Fatalf("old customer reconciliation state wrong: %+v", firstState)
		}
		if secondState.Checkouts[fresh.ID] != checkoutStatusPaid || secondState.Attempts[freshAttempt] != "paid" ||
			secondState.Redemptions[fresh.ID] != "payment_completed" || secondState.CouponRedemptionCount != 1 ||
			secondState.CouponRedeemedCount != 1 || secondState.PaidInvoices != 1 || secondState.ActivationEvents != 1 ||
			secondState.Reconciliations != 0 || secondState.SubscriptionStatus != "active" {
			t.Fatalf("new customer payment state wrong: %+v", secondState)
		}
	})

	t.Run("I_PerCustomerLimitOne", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "REMI", 5, 1)
		planID := starterPlan(env)
		first := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMI")
		remediationInsertAttempt(t, env, tenantID, first.ID, "plink_remi_1", first.TotalAmount)
		api := &API{pool: env.pool}
		if _, err := api.createSubscriptionCheckout(t.Context(), tenantID, userID, planID, "REMI"); err == nil ||
			remediationValidationCode(err) != "CUSTOMER_REDEMPTION_LIMIT_REACHED" {
			t.Fatalf("per-customer limit not enforced while pending: %v code=%s", err, remediationValidationCode(err))
		}
		remediationExpire(t, env, time.Now().Add(48*time.Hour))
		second := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMI")
		secondAttempt := remediationInsertAttempt(t, env, tenantID, second.ID, "plink_remi_2", second.TotalAmount)
		if _, err := api.createSubscriptionCheckout(t.Context(), tenantID, userID, planID, "REMI"); err == nil ||
			remediationValidationCode(err) != "CUSTOMER_REDEMPTION_LIMIT_REACHED" {
			t.Fatalf("per-customer limit not enforced after reapply: %v code=%s", err, remediationValidationCode(err))
		}
		code, body := remediationWebhook(t, env, secret, "payment_link.paid", "plink_remi_1", "paid")
		if code != http.StatusOK {
			t.Fatalf("old payment: %d %s", code, body)
		}
		code, body = remediationWebhook(t, env, secret, "payment_link.paid", "plink_remi_2", "paid")
		if code != http.StatusOK {
			t.Fatalf("new payment: %d %s", code, body)
		}
		s := remediationSnapshotState(t, env, tenantID, "REMI")
		remediationAssertQuota(t, s)
		if s.Checkouts[second.ID] != checkoutStatusPaid || s.Attempts[secondAttempt] != "paid" ||
			s.Redemptions[second.ID] != "payment_completed" || s.CouponRedemptionCount != 1 ||
			s.CouponRedeemedCount != 1 || s.ActiveRedemptions != 1 || s.PaidInvoices != 1 ||
			s.ActivationEvents != 1 || s.Reconciliations != 1 {
			t.Fatalf("per-customer limit scenario state wrong: %+v", s)
		}
	})

	t.Run("J_LatePaymentAfterIndependentSubscriptionChange", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "REMJ", 1, 1)
		planID := starterPlan(env)
		old := remediationCreateCheckout(t, env, tenantID, userID, planID, "REMJ")
		oldAttempt := remediationInsertAttempt(t, env, tenantID, old.ID, "plink_remj_old", old.TotalAmount)
		remediationExpire(t, env, time.Now().Add(48*time.Hour))
		// Independent subscription purchase without coupon changes the tenant state.
		independent := remediationCreateCheckout(t, env, tenantID, userID, remediationPlanID(t, env, "growth"), "")
		api := &API{pool: env.pool}
		if err := api.activateSubscriptionCheckout(t.Context(), tenantID, independent.ID, "independent-order"); err != nil {
			t.Fatalf("independent activation: %v", err)
		}
		before := remediationSnapshotState(t, env, tenantID, "REMJ")
		code, body := remediationWebhook(t, env, secret, "payment_link.paid", "plink_remj_old", "paid")
		if code != http.StatusOK {
			t.Fatalf("late payment after independent state: %d %s", code, body)
		}
		after := remediationSnapshotState(t, env, tenantID, "REMJ")
		remediationAssertQuota(t, after)
		if after.Checkouts[old.ID] != checkoutStatusReconciliationRequired || after.Attempts[oldAttempt] != "reconciliation_required" ||
			after.Redemptions[old.ID] != "expired" || after.PaidInvoices != before.PaidInvoices ||
			after.ActivationEvents != before.ActivationEvents ||
			after.SubscriptionStatus != before.SubscriptionStatus || after.SubscriptionPlanID != before.SubscriptionPlanID ||
			after.SubscriptionPeriodStart != before.SubscriptionPeriodStart || after.SubscriptionPeriodEnd != before.SubscriptionPeriodEnd ||
			after.SubscriptionProviderSub != before.SubscriptionProviderSub || after.Reconciliations != 1 {
			t.Fatalf("late payment altered independent subscription state: before=%+v after=%+v", before, after)
		}
	})
}

func TestRemediationFailedPaymentLifecycle(t *testing.T) {
	const secret = "remediation-webhook-secret"
	starterPlan := func(env *testEnv) string { return remediationPlanID(t, env, "starter") }

	t.Run("1_SignedFailedWebhook", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "FAIL1", 1, 1)
		checkout := remediationCreateCheckout(t, env, tenantID, userID, starterPlan(env), "FAIL1")
		attempt := remediationInsertAttempt(t, env, tenantID, checkout.ID, "plink_fail1", checkout.TotalAmount)
		code, body := remediationWebhook(t, env, secret, "payment_link.failed", "plink_fail1", "failed")
		if code != http.StatusOK {
			t.Fatalf("failed webhook: %d %s", code, body)
		}
		s := remediationSnapshotState(t, env, tenantID, "FAIL1")
		remediationAssertQuota(t, s)
		if s.Checkouts[checkout.ID] != checkoutStatusFailed || s.Attempts[attempt] != "failed" ||
			s.Redemptions[checkout.ID] != "cancelled" || s.Payments[checkout.ID] != "failed" ||
			s.CouponRedemptionCount != 0 || s.CouponRedeemedCount != 0 || s.ActiveRedemptions != 0 ||
			s.PaidInvoices != 0 || s.ActivationEvents != 0 || s.Reconciliations != 0 || s.SubscriptionStatus == "active" {
			t.Fatalf("failed webhook state wrong: %+v", s)
		}
	})

	t.Run("2_DuplicateFailedWebhook", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "FAIL2", 1, 1)
		checkout := remediationCreateCheckout(t, env, tenantID, userID, starterPlan(env), "FAIL2")
		attempt := remediationInsertAttempt(t, env, tenantID, checkout.ID, "plink_fail2", checkout.TotalAmount)
		for i := 0; i < 2; i++ {
			code, body := remediationWebhook(t, env, secret, "payment_link.failed", "plink_fail2", "failed")
			if code != http.StatusOK {
				t.Fatalf("failed webhook %d: %d %s", i, code, body)
			}
		}
		s := remediationSnapshotState(t, env, tenantID, "FAIL2")
		remediationAssertQuota(t, s)
		if s.Checkouts[checkout.ID] != checkoutStatusFailed || s.Attempts[attempt] != "failed" ||
			s.Redemptions[checkout.ID] != "cancelled" || s.CouponRedemptionCount != 0 || s.PaidInvoices != 0 ||
			s.ActivationEvents != 0 || s.Reconciliations != 0 {
			t.Fatalf("duplicate failed webhook state wrong: %+v", s)
		}
	})

	t.Run("3_FailedThenSuccessfulPayment", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "FAIL3", 1, 1)
		checkout := remediationCreateCheckout(t, env, tenantID, userID, starterPlan(env), "FAIL3")
		attempt := remediationInsertAttempt(t, env, tenantID, checkout.ID, "plink_fail3", checkout.TotalAmount)
		code, body := remediationWebhook(t, env, secret, "payment_link.failed", "plink_fail3", "failed")
		if code != http.StatusOK {
			t.Fatalf("failed event: %d %s", code, body)
		}
		code, body = remediationWebhook(t, env, secret, "payment_link.paid", "plink_fail3", "paid")
		if code != http.StatusOK {
			t.Fatalf("successful event after failed: %d %s", code, body)
		}
		s := remediationSnapshotState(t, env, tenantID, "FAIL3")
		remediationAssertQuota(t, s)
		if s.Checkouts[checkout.ID] != checkoutStatusReconciliationRequired || s.Attempts[attempt] != "reconciliation_required" ||
			s.Redemptions[checkout.ID] != "cancelled" || s.CouponRedemptionCount != 0 || s.CouponRedeemedCount != 0 ||
			s.PaidInvoices != 0 || s.ActivationEvents != 0 || s.Reconciliations != 1 || s.OpenReconciliations != 1 {
			t.Fatalf("failed then paid state wrong: %+v", s)
		}
	})

	t.Run("4_SuccessfulThenDelayedFailed", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "FAIL4", 1, 1)
		checkout := remediationCreateCheckout(t, env, tenantID, userID, starterPlan(env), "FAIL4")
		attempt := remediationInsertAttempt(t, env, tenantID, checkout.ID, "plink_fail4", checkout.TotalAmount)
		code, body := remediationWebhook(t, env, secret, "payment_link.paid", "plink_fail4", "paid")
		if code != http.StatusOK {
			t.Fatalf("paid event: %d %s", code, body)
		}
		before := remediationSnapshotState(t, env, tenantID, "FAIL4")
		code, body = remediationWebhook(t, env, secret, "payment_link.failed", "plink_fail4", "failed")
		if code != http.StatusOK {
			t.Fatalf("delayed failed event: %d %s", code, body)
		}
		after := remediationSnapshotState(t, env, tenantID, "FAIL4")
		if !reflect.DeepEqual(after, before) {
			t.Fatalf("delayed failed event changed paid state: before=%+v after=%+v", before, after)
		}
		if before.Checkouts[checkout.ID] != checkoutStatusPaid || before.Attempts[attempt] != "paid" ||
			before.Redemptions[checkout.ID] != "payment_completed" || before.PaidInvoices != 1 ||
			before.ActivationEvents != 1 || before.CouponRedemptionCount != 1 || before.CouponRedeemedCount != 1 ||
			before.Reconciliations != 0 {
			t.Fatalf("paid state before delayed failure wrong: %+v", before)
		}
	})

	t.Run("5_CancelledPayment", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "FAIL5", 1, 1)
		checkout := remediationCreateCheckout(t, env, tenantID, userID, starterPlan(env), "FAIL5")
		attempt := remediationInsertAttempt(t, env, tenantID, checkout.ID, "plink_fail5", checkout.TotalAmount)
		code, body := remediationWebhook(t, env, secret, "payment_link.cancelled", "plink_fail5", "cancelled")
		if code != http.StatusOK {
			t.Fatalf("cancelled event: %d %s", code, body)
		}
		s := remediationSnapshotState(t, env, tenantID, "FAIL5")
		remediationAssertQuota(t, s)
		if s.Checkouts[checkout.ID] != checkoutStatusCancelled || s.Attempts[attempt] != "cancelled" ||
			s.Redemptions[checkout.ID] != "cancelled" || s.Payments[checkout.ID] != "not_applicable" ||
			s.CouponRedemptionCount != 0 || s.PaidInvoices != 0 || s.ActivationEvents != 0 || s.Reconciliations != 0 {
			t.Fatalf("cancelled payment state wrong: %+v", s)
		}
	})

	t.Run("6_ProviderOrderCreationError", func(t *testing.T) {
		env, adminToken, _, token, tenantID, _ := remediationSetupCase(t, "FAIL6", 1, 1)
		_ = adminToken
		original := createHostedSubscriptionCheckout
		createHostedSubscriptionCheckout = func(context.Context, string, map[string]any, integrations.CheckoutRequest) (integrations.CheckoutResult, error) {
			return integrations.CheckoutResult{}, errors.New("provider rejected order")
		}
		t.Cleanup(func() { createHostedSubscriptionCheckout = original })
		resp, body := env.do(t, http.MethodPost, "/api/v1/settings/subscription/checkout", token, map[string]any{
			"plan_id": starterPlan(env), "coupon_code": "FAIL6",
		})
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("provider error status = %d, want 422: %s", resp.StatusCode, body)
		}
		s := remediationSnapshotState(t, env, tenantID, "FAIL6")
		remediationAssertQuota(t, s)
		var tryCount, pendingCount int
		for _, status := range s.Checkouts {
			if status == checkoutStatusFailed {
				tryCount++
			}
			if status == checkoutStatusPending {
				pendingCount++
			}
		}
		if tryCount != 1 || pendingCount != 0 || s.CouponRedemptionCount != 0 || s.ActiveRedemptions != 0 ||
			s.PaidInvoices != 0 || s.ActivationEvents != 0 || s.Reconciliations != 1 || s.OpenReconciliations != 1 ||
			s.ReconciliationReasons["provider_order_unresolved"] != 1 {
			t.Fatalf("provider error compensation state wrong: %+v", s)
		}
	})

	t.Run("7_ProviderOrderCreationTimeout", func(t *testing.T) {
		env, _, _, token, tenantID, _ := remediationSetupCase(t, "FAIL7", 1, 1)
		originalOrder := createRazorpaySubscriptionOrder
		createRazorpaySubscriptionOrder = func(context.Context, map[string]any, decimal.Decimal, string, string, map[string]string) (integrations.RazorpayOrder, error) {
			return integrations.RazorpayOrder{}, fmt.Errorf("request timed out: %w", context.DeadlineExceeded)
		}
		t.Cleanup(func() { createRazorpaySubscriptionOrder = originalOrder })
		resp, body := env.do(t, http.MethodPost, "/api/v1/settings/subscription/razorpay/order", token, map[string]any{
			"plan_id": starterPlan(env), "coupon_code": "FAIL7",
		})
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("provider timeout status = %d, want 500: %s", resp.StatusCode, body)
		}
		s := remediationSnapshotState(t, env, tenantID, "FAIL7")
		remediationAssertQuota(t, s)
		if s.CouponRedemptionCount != 0 || s.ActiveRedemptions != 0 || s.PaidInvoices != 0 ||
			s.ActivationEvents != 0 || s.Reconciliations != 1 || s.OpenReconciliations != 1 ||
			s.ReconciliationReasons["provider_order_unresolved"] != 1 {
			t.Fatalf("provider timeout compensation state wrong: %+v", s)
		}
		var details string
		_ = env.pool.QueryRow(t.Context(), `SELECT details::text FROM payment_reconciliations WHERE tenant_id=$1`, tenantID).Scan(&details)
		if !strings.Contains(details, `"timeout": true`) && !strings.Contains(details, `"timeout":true`) {
			t.Fatalf("timeout reconciliation details missing timeout flag: %s", details)
		}
	})

	t.Run("8_WebhookUnknownPayment", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "FAIL8", 1, 1)
		checkout := remediationCreateCheckout(t, env, tenantID, userID, starterPlan(env), "FAIL8")
		attempt := remediationInsertAttempt(t, env, tenantID, checkout.ID, "plink_fail8", checkout.TotalAmount)
		before := remediationSnapshotState(t, env, tenantID, "FAIL8")
		code, _ := remediationWebhook(t, env, secret, "payment_link.paid", "plink_unknown_xyz", "paid")
		if code != http.StatusNotFound {
			t.Fatalf("unknown payment webhook status = %d, want 404", code)
		}
		after := remediationSnapshotState(t, env, tenantID, "FAIL8")
		if !reflect.DeepEqual(after, before) {
			t.Fatalf("unknown payment webhook mutated state: before=%+v after=%+v", before, after)
		}
		if after.Checkouts[checkout.ID] != checkoutStatusPending || after.Attempts[attempt] != "created" {
			t.Fatalf("unknown payment state changed: %+v", after)
		}
	})

	t.Run("9_WebhookWrongCheckout", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "FAIL9", 1, 1)
		checkout := remediationCreateCheckout(t, env, tenantID, userID, starterPlan(env), "FAIL9")
		attempt := remediationInsertAttempt(t, env, tenantID, checkout.ID, "plink_fail9", checkout.TotalAmount)
		_, otherTenant, otherUser := remediationRegister(t, env, "fail9-other@test.example", "Other Buyer", "")
		otherCheckout := remediationCreateCheckout(t, env, otherTenant, otherUser, starterPlan(env), "")
		if _, err := env.pool.Exec(t.Context(), `
			UPDATE payment_attempts SET subscription_checkout_id=$2 WHERE id=$1`, attempt, otherCheckout.ID); err != nil {
			t.Fatal(err)
		}
		before := remediationSnapshotState(t, env, tenantID, "FAIL9")
		code, _ := remediationWebhook(t, env, secret, "payment_link.paid", "plink_fail9", "paid")
		if code == http.StatusOK {
			t.Fatalf("wrong checkout webhook unexpectedly succeeded")
		}
		after := remediationSnapshotState(t, env, tenantID, "FAIL9")
		if !reflect.DeepEqual(after, before) {
			t.Fatalf("wrong checkout webhook mutated state: before=%+v after=%+v", before, after)
		}
		var otherStatus, otherAttempt string
		_ = env.pool.QueryRow(t.Context(), `SELECT status FROM subscription_checkouts WHERE id=$1`, otherCheckout.ID).Scan(&otherStatus)
		_ = env.pool.QueryRow(t.Context(), `SELECT status FROM payment_attempts WHERE id=$1`, attempt).Scan(&otherAttempt)
		if otherStatus != checkoutStatusPending || otherAttempt != "created" {
			t.Fatalf("wrong checkout or attempt changed: checkout=%s attempt=%s", otherStatus, otherAttempt)
		}
	})

	t.Run("10_ConcurrentFailedAndSuccessfulEvents", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "FAIL10", 1, 1)
		checkout := remediationCreateCheckout(t, env, tenantID, userID, starterPlan(env), "FAIL10")
		attempt := remediationInsertAttempt(t, env, tenantID, checkout.ID, "plink_fail10", checkout.TotalAmount)
		var wg sync.WaitGroup
		results := make([][2]any, 2)
		events := [][2]string{{"payment_link.failed", "failed"}, {"payment_link.paid", "paid"}}
		for i, ev := range events {
			wg.Add(1)
			go func(i int, event, status string) {
				defer wg.Done()
				code, body, err := remediationWebhookRaw(env.server.URL, secret, event, "plink_fail10", status)
				results[i] = [2]any{code, fmt.Sprint(body, err)}
			}(i, ev[0], ev[1])
		}
		wg.Wait()
		for i, res := range results {
			if res[0] != http.StatusOK {
				t.Fatalf("concurrent event %d failed: %v", i, res)
			}
		}
		s := remediationSnapshotState(t, env, tenantID, "FAIL10")
		remediationAssertQuota(t, s)
		paidWon := s.Checkouts[checkout.ID] == checkoutStatusPaid && s.Attempts[attempt] == "paid" &&
			s.Redemptions[checkout.ID] == "payment_completed" && s.CouponRedemptionCount == 1 &&
			s.CouponRedeemedCount == 1 && s.PaidInvoices == 1 && s.ActivationEvents == 1 && s.Reconciliations == 0
		failedWon := s.Checkouts[checkout.ID] == checkoutStatusReconciliationRequired &&
			s.Attempts[attempt] == "reconciliation_required" && s.Redemptions[checkout.ID] == "cancelled" &&
			s.CouponRedemptionCount == 0 && s.CouponRedeemedCount == 0 && s.PaidInvoices == 0 &&
			s.ActivationEvents == 0 && s.Reconciliations == 1
		if !paidWon && !failedWon {
			t.Fatalf("concurrent failed/success state inconsistent: %+v", s)
		}
	})

	t.Run("11_ExpiryWorkerRacesPaymentWebhook", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "FAIL11", 1, 1)
		checkout := remediationCreateCheckout(t, env, tenantID, userID, starterPlan(env), "FAIL11")
		attempt := remediationInsertAttempt(t, env, tenantID, checkout.ID, "plink_fail11", checkout.TotalAmount)
		var wg sync.WaitGroup
		var webhookCode int
		var webhookBody string
		var webhookErr, expiryErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			worker := crm.NewWorker(env.pool, crm.WithNow(func() time.Time { return time.Now().Add(48 * time.Hour) }))
			expiryErr = worker.ProcessCouponExpiryOnce(t.Context())
		}()
		go func() {
			defer wg.Done()
			webhookCode, webhookBody, webhookErr = remediationWebhookRaw(env.server.URL, secret, "payment_link.paid", "plink_fail11", "paid")
		}()
		wg.Wait()
		if webhookErr != nil || expiryErr != nil || webhookCode != http.StatusOK {
			t.Fatalf("expiry/webhook race: code=%d body=%s webhook_err=%v expiry_err=%v", webhookCode, webhookBody, webhookErr, expiryErr)
		}
		s := remediationSnapshotState(t, env, tenantID, "FAIL11")
		remediationAssertQuota(t, s)
		paidWon := s.Checkouts[checkout.ID] == checkoutStatusPaid && s.Attempts[attempt] == "paid" &&
			s.Redemptions[checkout.ID] == "payment_completed" && s.CouponRedemptionCount == 1 &&
			s.CouponRedeemedCount == 1 && s.PaidInvoices == 1 && s.ActivationEvents == 1 && s.Reconciliations == 0
		expiredFirst := s.Checkouts[checkout.ID] == checkoutStatusReconciliationRequired &&
			s.Attempts[attempt] == "reconciliation_required" && s.Redemptions[checkout.ID] == "expired" &&
			s.CouponRedemptionCount == 0 && s.CouponRedeemedCount == 0 && s.PaidInvoices == 0 &&
			s.ActivationEvents == 0 && s.Reconciliations == 1
		if !paidWon && !expiredFirst {
			t.Fatalf("expiry/webhook race state inconsistent: %+v", s)
		}
	})
}
