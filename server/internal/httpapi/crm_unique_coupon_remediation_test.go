package httpapi

import (
	"net/http"
	"testing"
	"time"
)

func remediationUniqueCouponSetup(t *testing.T, leadEmail string) (*testEnv, string, string, string, string) {
	t.Helper()
	env, adminToken, _, _ := crmSetup(t)
	prefix := "UNIQ"
	expires := time.Now().AddDate(0, 1, 0).Format("2006-01-02")
	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/crm/coupon-campaigns", adminToken, map[string]any{
		"name": "Unique remediation campaign", "mode": "unique", "code_prefix": prefix,
		"discount_type": "percentage", "discount_value": "10", "expires_at": expires,
		"max_redemptions": 5, "max_redemptions_per_customer": 1,
		"new_customers_eligible": true, "existing_customers_eligible": true,
		"discount_duration": "one_time", "status": "active",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create unique campaign: %d %s", resp.StatusCode, body)
	}
	campaignID := dataMap(t, body)["id"].(string)
	lead := createTestLead(t, env, adminToken, map[string]any{
		"company_name": "Unique Buyer Mills", "contact_name": "Unique Buyer", "email": leadEmail,
	})
	leadID := lead["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/coupon-campaigns/"+campaignID+"/generate", adminToken, map[string]any{
		"lead_ids": []string{leadID},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("generate unique coupon: %d %s", resp.StatusCode, body)
	}
	coupons := dataMap(t, body)["coupons"].([]any)
	if len(coupons) != 1 {
		t.Fatalf("generated coupons = %d, want 1", len(coupons))
	}
	code := coupons[0].(map[string]any)["code"].(string)
	var couponID string
	if err := env.pool.QueryRow(t.Context(), `SELECT id::text FROM crm_coupons WHERE code=$1`, code).Scan(&couponID); err != nil {
		t.Fatalf("coupon row: %v", err)
	}
	return env, adminToken, couponID, code, leadID
}

func TestRemediationUniqueCouponIdentityBinding(t *testing.T) {
	t.Run("SnapshotMismatchFailsClosed", func(t *testing.T) {
		env, _, _, code, _ := remediationUniqueCouponSetup(t, "bound-owner@lead.test")
		_, tenantID, userID := remediationRegister(t, env, "different-buyer@test.example", "Different Buyer", "")
		planID := remediationPlanID(t, env, "starter")
		api := &API{pool: env.pool}
		_, err := api.createSubscriptionCheckout(t.Context(), tenantID, userID, planID, code)
		if err == nil || remediationValidationCode(err) != "ASSIGNED_TO_ANOTHER_CUSTOMER" {
			t.Fatalf("unique coupon snapshot mismatch error = %v code=%s, want ASSIGNED_TO_ANOTHER_CUSTOMER",
				err, remediationValidationCode(err))
		}
		var redemptions int
		_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_coupon_redemptions WHERE coupon_code=$1`, code).Scan(&redemptions)
		if redemptions != 0 {
			t.Fatalf("mismatched unique coupon created %d redemption rows", redemptions)
		}
	})

	t.Run("SnapshotWinsOverMutableLeadEmail", func(t *testing.T) {
		env, _, _, code, _ := remediationUniqueCouponSetup(t, "bound-owner@lead.test")
		_, tenantID, userID := remediationRegister(t, env, "mutable-buyer@test.example", "Mutable Buyer", "")
		planID := remediationPlanID(t, env, "starter")
		// Mutating the lead email must not silently rebind the unique coupon to
		// a different customer; the assigned_to_email snapshot is authoritative.
		if _, err := env.pool.Exec(t.Context(), `UPDATE crm_leads SET email='mutable-buyer@test.example' WHERE id IN (
			SELECT lead_id FROM crm_coupons WHERE code=$1)`, code); err != nil {
			t.Fatalf("mutate lead email: %v", err)
		}
		api := &API{pool: env.pool}
		_, err := api.createSubscriptionCheckout(t.Context(), tenantID, userID, planID, code)
		if err == nil || remediationValidationCode(err) != "ASSIGNED_TO_ANOTHER_CUSTOMER" {
			t.Fatalf("rebound unique coupon error = %v code=%s, want ASSIGNED_TO_ANOTHER_CUSTOMER",
				err, remediationValidationCode(err))
		}
	})

	t.Run("SnapshotMatchRequiresInputEmail", func(t *testing.T) {
		env, _, _, code, leadID := remediationUniqueCouponSetup(t, "matching-owner@lead.test")
		// Missing identity input fails closed even when the coupon is linked.
		_, tenantID, _ := remediationRegister(t, env, "someone-else@test.example", "Someone Else", "")
		api := &API{pool: env.pool}
		validation, found, err := api.checkCRMCoupon(t.Context(), env.pool, crmCouponCheckInput{
			Code: code, PlanCode: "starter", BillingFrequency: "monthly",
			Email: "", TenantID: tenantID, Now: time.Now(),
		})
		if err != nil || !found || validation == nil || validation.Valid || validation.Reason != "COUPON_IDENTITY_REQUIRED" {
			t.Fatalf("missing email identity validation = %+v found=%v err=%v, want COUPON_IDENTITY_REQUIRED", validation, found, err)
		}
		// Matching immutable snapshot succeeds.
		_, tenantID, userID := remediationRegister(t, env, "matching-owner@lead.test", "Matching Owner", "")
		checkout := remediationCreateCheckout(t, env, tenantID, userID, remediationPlanID(t, env, "starter"), code)
		var leadRef, redStatus string
		_ = env.pool.QueryRow(t.Context(), `
			SELECT COALESCE(lead_id::text,''), redemption_status FROM crm_coupon_redemptions
			WHERE coupon_code=$1 AND tenant_id=$2 AND subscription_checkout_id=$3
			ORDER BY created_at DESC LIMIT 1`, code, tenantID, checkout.ID).Scan(&leadRef, &redStatus)
		if leadRef != leadID || redStatus != "applied" {
			t.Fatalf("matching snapshot redemption wrong: lead=%s (want %s) status=%s", leadRef, leadID, redStatus)
		}
	})

	t.Run("BlankSnapshotRequiresConversionLink", func(t *testing.T) {
		env, _, couponID, code, leadID := remediationUniqueCouponSetup(t, "blank-snapshot@lead.test")
		if _, err := env.pool.Exec(t.Context(), `UPDATE crm_coupons SET assigned_to_email=NULL WHERE id=$1`, couponID); err != nil {
			t.Fatalf("blank snapshot setup: %v", err)
		}
		if _, err := env.pool.Exec(t.Context(), `UPDATE crm_leads SET email=NULL WHERE id=$1`, leadID); err != nil {
			t.Fatalf("blank lead email setup: %v", err)
		}
		_, tenantID, userID := remediationRegister(t, env, "unrelated-buyer@test.example", "Unrelated Buyer", "")
		planID := remediationPlanID(t, env, "starter")
		api := &API{pool: env.pool}

		// Blank snapshot + no explicit conversion link fails closed; an empty
		// snapshot never matches an arbitrary redeemer.
		_, err := api.createSubscriptionCheckout(t.Context(), tenantID, userID, planID, code)
		if err == nil || remediationValidationCode(err) != "ASSIGNED_TO_ANOTHER_CUSTOMER" {
			t.Fatalf("blank snapshot without conversion link error = %v code=%s, want ASSIGNED_TO_ANOTHER_CUSTOMER",
				err, remediationValidationCode(err))
		}
		var redemptions int
		_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_coupon_redemptions WHERE coupon_code=$1 AND tenant_id=$2`,
			code, tenantID).Scan(&redemptions)
		if redemptions != 0 {
			t.Fatalf("blank snapshot fail-open created %d redemptions", redemptions)
		}

		// Explicit CRM conversion link between coupon lead and tenant permits use.
		if _, err := env.pool.Exec(t.Context(), `
			INSERT INTO crm_conversions (lead_id, tenant_id, plan_code, payment_status)
			VALUES ($1,$2,'starter','pending')`, leadID, tenantID); err != nil {
			t.Fatalf("insert conversion link: %v", err)
		}
		checkout := remediationCreateCheckout(t, env, tenantID, userID, planID, code)
		var linkedLead, redStatus string
		_ = env.pool.QueryRow(t.Context(), `
			SELECT COALESCE(lead_id::text,''), redemption_status FROM crm_coupon_redemptions
			WHERE subscription_checkout_id=$1 AND tenant_id=$2`, checkout.ID, tenantID).Scan(&linkedLead, &redStatus)
		if linkedLead != leadID || redStatus != "applied" {
			t.Fatalf("linked blank snapshot redemption wrong: lead=%s (want %s) status=%s", linkedLead, leadID, redStatus)
		}
	})
}
