package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPartnerReferralCommissionAndSettlement(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	admin := env.register(t, "partner-admin@sewio.test", "SuperSecret123", "Partner Admin", "Partner Works")
	adminToken := admin.Data.SessionToken
	ctx := t.Context()
	if _, err := env.pool.Exec(ctx, `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `DELETE FROM partners WHERE code='PARTNER10'`); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/partners", adminToken, map[string]any{
		"code": "PARTNER10", "name": "Growth Partners", "email": "partner@example.test",
		"partner_type": "affiliate", "commission_type": "percent", "commission_value": "10",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create partner: %d %s", resp.StatusCode, body)
	}
	var partnerOut struct {
		Data struct {
			ID           string `json:"id"`
			ReferralLink string `json:"referral_link"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &partnerOut); err != nil {
		t.Fatal(err)
	}
	partnerID := partnerOut.Data.ID
	if partnerOut.Data.ReferralLink != "?ref=PARTNER10" {
		t.Fatalf("referral link = %s", partnerOut.Data.ReferralLink)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email": "referred@sewio.test", "password": "SuperSecret123",
		"display_name": "Referred Owner", "business_name": "Referred Works",
		"referral_code": "partner10",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("referred register: %d %s", resp.StatusCode, body)
	}
	var referred authBody
	if err := json.Unmarshal(body, &referred); err != nil {
		t.Fatal(err)
	}
	referredTenant := referred.Data.ActiveTenant.ID

	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email": "badref@sewio.test", "password": "SuperSecret123",
		"display_name": "Bad Ref", "business_name": "Bad Ref Works", "referral_code": "MISSING",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "NOT_FOUND") {
		t.Fatalf("invalid referral: %d %s", resp.StatusCode, body)
	}

	var subscriptionID string
	if err := env.pool.QueryRow(ctx, `SELECT id FROM subscriptions WHERE tenant_id=$1`, referredTenant).Scan(&subscriptionID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO subscription_invoices
			(tenant_id, subscription_id, invoice_number, period_start, period_end, description,
			 subtotal, tax_total, total, currency, status, paid_at)
		VALUES ($1,$2,'SAS-PARTNER-1',now()-interval '30 days',now(),'Sewio Growth subscription',
		        1000,180,1180,'INR','paid',now())`, referredTenant, subscriptionID); err != nil {
		t.Fatal(err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/partner-commissions/accrue", adminToken, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"created":1`) {
		t.Fatalf("accrue: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/partner-commissions/accrue", adminToken, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"created":0`) {
		t.Fatalf("accrue idempotency: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/partners/"+partnerID, adminToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"commission_amount":"100.0000"`) ||
		!strings.Contains(string(body), "Referred Works") || !strings.Contains(string(body), `"referral_code":"PARTNER10"`) {
		t.Fatalf("partner detail: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/partner-settlements", adminToken, map[string]any{
		"partner_id": partnerID, "period_start": "2026-11-01", "period_end": "2026-12-31",
		"notes": "November payout",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"commission_total":"100.0000"`) ||
		!strings.Contains(string(body), `"status":"draft"`) {
		t.Fatalf("settlement: %d %s", resp.StatusCode, body)
	}
	var settlementOut struct {
		Data struct {
			Settlement  partnerSettlement   `json:"settlement"`
			Commissions []partnerCommission `json:"commissions"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &settlementOut); err != nil {
		t.Fatal(err)
	}
	settlementID := settlementOut.Data.Settlement.ID
	if len(settlementOut.Data.Commissions) != 1 {
		t.Fatalf("settlement commissions = %d", len(settlementOut.Data.Commissions))
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/partner-settlements/"+settlementID+"/action", adminToken,
		map[string]any{"action": "approve"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"approved"`) {
		t.Fatalf("approve settlement: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/partner-settlements/"+settlementID+"/action", adminToken,
		map[string]any{"action": "pay"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"paid"`) {
		t.Fatalf("pay settlement: %d %s", resp.StatusCode, body)
	}
	var commissionStatus, attribution string
	if err := env.pool.QueryRow(ctx, `
		SELECT status, partner_id FROM partner_commissions WHERE partner_id=$1`, partnerID).
		Scan(&commissionStatus, &attribution); err != nil {
		t.Fatal(err)
	}
	if commissionStatus != "paid" || attribution != partnerID {
		t.Fatalf("commission status=%s partner=%s", commissionStatus, attribution)
	}
}
