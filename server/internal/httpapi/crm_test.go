package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/notify"
)

func crmReset(t *testing.T, env *testEnv) {
	t.Helper()
	_, err := env.pool.Exec(t.Context(), `
		TRUNCATE TABLE
			crm_webhook_receipts, crm_internal_notifications, crm_automation_log,
			crm_campaign_conversions, crm_signup_attributions, crm_attribution_tokens,
			crm_email_clicks, crm_email_tracking_links, crm_email_events,
			crm_coupon_redemptions, crm_coupon_assignments, crm_coupons, crm_coupon_campaigns,
			crm_campaign_recipients, crm_campaigns, crm_email_logs, crm_unsubscribes,
			crm_suppressions, crm_reminder_deliveries, crm_conversions, crm_offers,
			crm_meetings, crm_follow_up_tasks, crm_lead_feature_requests, crm_feature_requests,
			crm_lead_activities, crm_lead_status_history, crm_lead_import_rows, crm_lead_imports,
			crm_contacts, crm_leads, crm_companies CASCADE`)
	if err != nil {
		t.Fatalf("reset crm tables: %v", err)
	}
	// Restore seeded configuration that a test may have customised.
	_, err = env.pool.Exec(t.Context(), `
		DELETE FROM crm_email_templates WHERE NOT is_system;
		UPDATE crm_scoring_weights SET enabled=TRUE, weight = CASE factor_key
			WHEN 'garment_manufacturer_exporter' THEN 20
			WHEN 'uses_excel_or_manual' THEN 15
			WHEN 'multiple_production_processes' THEN 10
			WHEN 'inventory_management_problem' THEN 10
			WHEN 'identified_decision_maker' THEN 10
			WHEN 'expressed_interest' THEN 10
			WHEN 'requested_demo' THEN 10
			WHEN 'defined_budget' THEN 8
			WHEN 'requested_commercial_offer' THEN 7
			WHEN 'engagement_email_delivered' THEN 5
			WHEN 'engagement_email_opened' THEN 3
			WHEN 'engagement_pricing_clicked' THEN 20
			WHEN 'engagement_demo_clicked' THEN 20
			WHEN 'engagement_signup_visited' THEN 12
			WHEN 'engagement_trial_started' THEN 20
			WHEN 'engagement_coupon_redeemed' THEN 25
			WHEN 'engagement_payment_completed' THEN 40
			ELSE weight END;
		UPDATE crm_settings SET value='20'::jsonb WHERE key='quiet_hours_start';
		UPDATE crm_settings SET value='8'::jsonb WHERE key='quiet_hours_end';
		UPDATE crm_settings SET value='200'::jsonb WHERE key='daily_send_limit';
		UPDATE crm_settings SET value='24'::jsonb WHERE key='reminder_hours_before';
		UPDATE crm_settings SET value='"Asia/Kolkata"'::jsonb WHERE key='timezone';
		UPDATE crm_settings SET value='"last_touch"'::jsonb WHERE key='attribution_model';
		UPDATE crm_settings SET value='30'::jsonb WHERE key='attribution_window_days';
		UPDATE crm_settings SET value='"record_unattributed"'::jsonb WHERE key='signup_unmatched_action';
		UPDATE crm_settings SET value='180'::jsonb WHERE key='tracking_link_ttl_days';
		UPDATE crm_settings SET value='true'::jsonb WHERE key='open_tracking_enabled';
		UPDATE crm_settings SET value='1440'::jsonb WHERE key='coupon_pending_redemption_ttl_minutes';
		UPDATE crm_settings SET value='{"no_engagement_followup_enabled":true,"no_engagement_followup_days":3,"pricing_click_creates_task":true,"demo_click_notifies_rep":true,"signup_stops_emails":true,"coupon_redeemed_stops_promo":true,"payment_converts_lead":true}'::jsonb WHERE key='automation_rules';
		DELETE FROM crm_pipeline_stages WHERE code NOT IN
			('new','research_pending','contact_identified','first_email_sent','follow_up_pending','contacted',
			 'meeting_scheduled','demo_completed','trial_offered','negotiation','converted','not_interested',
			 'unresponsive','lost');`)
	if err != nil {
		t.Fatalf("reset crm config: %v", err)
	}
}

func crmSetup(t *testing.T) (*testEnv, string, string, string) {
	t.Helper()
	env := newTestEnv(t, nil, nil)
	crmReset(t, env)
	reg := env.register(t, "crm-admin@sewio.test", "SuperSecret123", "CRM Admin", "CRM Admin Workspace")
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, reg.Data.User.ID); err != nil {
		t.Fatalf("grant platform admin: %v", err)
	}
	return env, reg.Data.SessionToken, reg.Data.ActiveTenant.ID, reg.Data.User.Email
}

func dataMap(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode data map: %v; body=%s", err, body)
	}
	return env.Data
}

func dataList(t *testing.T, body []byte) []map[string]any {
	t.Helper()
	var env struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode data list: %v; body=%s", err, body)
	}
	return env.Data
}

func uploadCRMFile(t *testing.T, env *testEnv, token, filename, content string) (*http.Response, []byte) {
	t.Helper()
	buf := &bytes.Buffer{}
	writer := multipart.NewWriter(buf)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := io.WriteString(part, content); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, env.server.URL+"/api/v1/platform/crm/imports", buf)
	if err != nil {
		t.Fatalf("new upload request: %v", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

func num(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	}
	return 0
}

func createTestLead(t *testing.T, env *testEnv, token string, payload map[string]any) map[string]any {
	t.Helper()
	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/crm/leads", token, payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create lead: %d %s", resp.StatusCode, body)
	}
	return dataMap(t, body)
}

func TestCRMImportDedupeAndReimport(t *testing.T) {
	env, token, _, _ := crmSetup(t)

	// Authorization: non-admin cannot access CRM.
	other := env.register(t, "normal@sewio.test", "SuperSecret123", "Normal User", "Normal Works")
	resp, _ := env.do(t, http.MethodGet, "/api/v1/platform/crm/leads", other.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin CRM status = %d, want 403", resp.StatusCode)
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/platform/crm/settings", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "pipeline_stages") || !strings.Contains(string(body), "scoring_weights") {
		t.Fatalf("settings: %d %s", resp.StatusCode, body)
	}

	csv1 := `Company Name,Contact Person,Designation,Email,Phone,City,Business Category,Original Lead Score,Source URL,Notes
ABC Garments,Ravi Kumar,Owner,ravi@abc.test,+91 98765 43210,Tiruppur,Garment Manufacturer,80,https://source.test/abc,Original note
ABC Garments,Ravi Kumar,Owner,ravi@abc.test,9876543210,Tiruppur,Garment Manufacturer,80,https://source.test/abc,Duplicate row
Invalid Row,,,,bad-email,,Coimbatore,Textile,40,,Bad email row
XYZ Textiles,Meena,Proprietor,meena@xyz.test,,Erode,Exporter,60,,Keep this
`
	resp, body = uploadCRMFile(t, env, token, "prospects.csv", csv1)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload import: %d %s", resp.StatusCode, body)
	}
	uploaded := dataMap(t, body)
	job := uploaded["job"].(map[string]any)
	if job["status"] != "validated" {
		t.Fatalf("job status = %v, want validated", job["status"])
	}
	if num(job["total_rows"]) != 4 || num(job["valid_rows"]) != 2 || num(job["duplicate_rows"]) != 1 || num(job["invalid_rows"]) != 1 {
		t.Fatalf("unexpected import counts: %v", job)
	}
	mapping := uploaded["suggested_mapping"].(map[string]any)
	if mapping["company_name"] != "Company Name" || mapping["email"] != "Email" || mapping["source_url"] != "Source URL" || mapping["original_lead_score"] != "Original Lead Score" {
		t.Fatalf("suggested mapping wrong: %v", mapping)
	}
	importID := job["id"].(string)

	// Invalid mapping is rejected.
	resp, _ = env.do(t, http.MethodPatch, "/api/v1/platform/crm/imports/"+importID+"/mapping", token, map[string]any{
		"column_mapping": map[string]string{"company_name": "Nope"},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid mapping status = %d, want 422", resp.StatusCode)
	}

	// Confirm with skip duplicate strategy.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/imports/"+importID+"/confirm", token, map[string]any{"duplicate_strategy": "skip"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm import: %d %s", resp.StatusCode, body)
	}
	confirmed := dataMap(t, body)
	job = confirmed["job"].(map[string]any)
	if job["status"] != "completed" || num(job["imported_rows"]) != 2 || num(job["skipped_rows"]) != 1 || num(job["invalid_rows"]) != 1 {
		t.Fatalf("unexpected completed import: %v", job)
	}
	// Confirming twice is rejected.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/imports/"+importID+"/confirm", token, map[string]any{"duplicate_strategy": "skip"})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second confirm status = %d, want 409", resp.StatusCode)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/leads?q=ABC", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list leads: %d %s", resp.StatusCode, body)
	}
	leads := dataList(t, body)
	if len(leads) != 1 {
		t.Fatalf("search ABC returned %d leads", len(leads))
	}
	leadID := leads[0]["id"].(string)
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/leads/"+leadID, token, nil)
	detail := dataMap(t, body)
	if detail["notes"] != "Original note" || detail["source_url"] != "https://source.test/abc" ||
		num(detail["original_lead_score"]) != 80 || detail["city"] != "Tiruppur" || detail["email"] != "ravi@abc.test" {
		t.Fatalf("imported lead fields not preserved: %v", detail)
	}

	// No campaign is ever created by an import.
	var campaigns int
	if err := env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_campaigns`).Scan(&campaigns); err != nil || campaigns != 0 {
		t.Fatalf("import created %d campaigns, want 0 (err=%v)", campaigns, err)
	}

	// Re-import an updated workbook: one duplicate updated, one new lead, no duplicates created.
	csv2 := `Company Name,Contact Person,Email,Phone,City,Business Category,Original Lead Score,Source URL,Notes
ABC Garments,Ravi Kumar,ravi@abc.test,9123456789,Tiruppur,Garment Manufacturer,85,,Updated note
New Co,Arun,arun@new.test,9000000001,Coimbatore,Textile,55,,Brand new
`
	resp, body = uploadCRMFile(t, env, token, "prospects-v2.csv", csv2)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload reimport: %d %s", resp.StatusCode, body)
	}
	job2 := dataMap(t, body)["job"].(map[string]any)
	if num(job2["valid_rows"]) != 1 || num(job2["duplicate_rows"]) != 1 {
		t.Fatalf("reimport counts: %v", job2)
	}
	import2 := job2["id"].(string)
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/crm/imports/"+import2+"/mapping", token, map[string]any{
		"column_mapping":     dataMap(t, body)["suggested_mapping"],
		"duplicate_strategy": "update",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("remap reimport: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/imports/"+import2+"/confirm", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm reimport: %d %s", resp.StatusCode, body)
	}
	job2 = dataMap(t, body)["job"].(map[string]any)
	if num(job2["updated_rows"]) != 1 || num(job2["imported_rows"]) != 1 {
		t.Fatalf("reimport result: %v", job2)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/leads/"+leadID, token, nil)
	detail = dataMap(t, body)
	if detail["phone"] != "9123456789" || num(detail["original_lead_score"]) != 85 ||
		!strings.Contains(detail["notes"].(string), "Original note") || !strings.Contains(detail["notes"].(string), "Updated note") {
		t.Fatalf("duplicate update did not preserve/merge fields: %v", detail)
	}
	if detail["source_url"] != "https://source.test/abc" {
		t.Fatalf("source_url was not preserved on re-import: %v", detail["source_url"])
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/leads", token, nil)
	if len(dataList(t, body)) != 3 {
		t.Fatalf("expected 3 leads after reimport, got %s", body)
	}

	// Import history is recorded with filename, user and result.
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/imports", token, nil)
	imports := dataList(t, body)
	if len(imports) != 2 || imports[0]["file_name"] != "prospects-v2.csv" || imports[0]["imported_by_name"] != "CRM Admin" {
		t.Fatalf("import history: %s", body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/audit-logs", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "crm.import_confirmed") {
		t.Fatalf("audit logs missing import confirmation: %s", body)
	}
}

func TestCRMLeadLifecycleScoringOffersMeetingsAndConversion(t *testing.T) {
	env, token, tenantID, _ := crmSetup(t)

	lead := createTestLead(t, env, token, map[string]any{
		"company_name": "Lifecycle Garments", "contact_name": "Karthik", "email": "karthik@lifecycle.test",
		"phone": "9888877777", "city": "Tiruppur", "state": "Tamil Nadu", "business_category": "Garment Manufacturer",
		"source": "Tiruppur Expo", "discovery": map[string]any{"uses_excel": true},
		"discovery_verified": map[string]any{"uses_excel": true},
	})
	leadID := lead["id"].(string)
	// Garment category (20) + verified Excel (15) = 35.
	if num(lead["current_lead_score"]) != 35 || lead["score_source"] != "auto" {
		t.Fatalf("initial score = %v (%v), want 35 auto", lead["current_lead_score"], lead["score_source"])
	}
	// Unverified assumptions do not earn points.
	resp, body := env.do(t, http.MethodPatch, "/api/v1/platform/crm/leads/"+leadID, token, map[string]any{
		"discovery": map[string]any{"uses_excel": true, "decision_maker": "Karthik"}, "discovery_verified": map[string]any{},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch lead: %d %s", resp.StatusCode, body)
	}
	if num(dataMap(t, body)["current_lead_score"]) != 20 {
		t.Fatalf("unverified discovery earned points: %s", body)
	}
	// Manual score is clearly distinguished, then switched back to auto.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+leadID+"/score", token, map[string]any{"mode": "manual", "manual_score": 88})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("manual score: %d %s", resp.StatusCode, body)
	}
	scored := dataMap(t, body)
	if num(scored["current_lead_score"]) != 88 || num(scored["manual_score"]) != 88 || scored["score_source"] != "manual" {
		t.Fatalf("manual score not stored: %s", body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+leadID+"/score", token, map[string]any{"mode": "auto"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("auto score: %d %s", resp.StatusCode, body)
	}
	scored = dataMap(t, body)
	if num(scored["current_lead_score"]) != 20 || scored["score_source"] != "auto" || scored["manual_score"] != nil {
		t.Fatalf("auto recalculation wrong: %s", body)
	}
	// Verify decision-maker + Excel => 45.
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/crm/leads/"+leadID, token, map[string]any{
		"discovery":          map[string]any{"uses_excel": true, "decision_maker": "Karthik"},
		"discovery_verified": map[string]any{"uses_excel": true, "decision_maker": true},
	})
	if resp.StatusCode != http.StatusOK || num(dataMap(t, body)["current_lead_score"]) != 45 {
		t.Fatalf("verified score update: %d %s", resp.StatusCode, body)
	}
	// Scoring weights are configurable.
	resp, body = env.do(t, http.MethodPut, "/api/v1/platform/crm/scoring-weights", token, map[string]any{
		"weights": []map[string]any{{"factor_key": "garment_manufacturer_exporter", "weight": 25, "enabled": true}},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update weights: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/leads/"+leadID, token, nil)
	if num(dataMap(t, body)["current_lead_score"]) != 50 {
		t.Fatalf("weight change not applied to auto score: %s", body)
	}

	// Status transitions and history.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+leadID+"/status", token, map[string]any{"status_code": "contacted", "reason": "Called prospect"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status update: %d %s", resp.StatusCode, body)
	}
	history := dataMap(t, body)["status_history"].([]any)
	if len(history) < 2 || history[0].(map[string]any)["to_status_code"] != "contacted" ||
		history[0].(map[string]any)["from_status_code"] != "new" || history[0].(map[string]any)["changed_by_name"] != "CRM Admin" {
		t.Fatalf("status history not recorded: %v", history)
	}
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+leadID+"/status", token, map[string]any{"status_code": "bogus"})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unknown status = %d, want 422", resp.StatusCode)
	}

	// Configure a custom pipeline stage.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/pipeline-stages", token, map[string]any{"code": "site_visit", "name": "Site Visit", "sort_order": 65})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create stage: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+leadID+"/status", token, map[string]any{"status_code": "site_visit"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("custom stage transition failed: %d", resp.StatusCode)
	}

	// Feature requests grouped across leads.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+leadID+"/feature-requests", token, map[string]any{
		"name": "Production planning", "description": "Plan orders across lines", "business_justification": "Manual scheduling", "priority": "high",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add feature request: %d %s", resp.StatusCode, body)
	}
	lead2 := createTestLead(t, env, token, map[string]any{
		"company_name": "Second Knits", "contact_name": "Divya", "email": "divya@second.test", "city": "Erode", "business_category": "Knitting",
	})
	lead2ID := lead2["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+lead2ID+"/feature-requests", token, map[string]any{
		"name": "production  planning", "priority": "urgent",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add duplicate feature request: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/feature-requests", token, nil)
	features := dataList(t, body)
	if len(features) != 1 || features[0]["name"] != "Production planning" || num(features[0]["requesting_customers"]) != 2 {
		t.Fatalf("feature requests not grouped: %s", body)
	}
	featureID := features[0]["id"].(string)
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/crm/feature-requests/"+featureID, token, map[string]any{
		"current_status": "planned", "available_in_sewio": false, "included_in_standard": true, "requires_paid_customization": false,
	})
	if resp.StatusCode != http.StatusOK || dataMap(t, body)["current_status"] != "planned" {
		t.Fatalf("update feature request: %d %s", resp.StatusCode, body)
	}

	// Offers: multiple offers, discount math, acceptance records milestone only.
	var subsBefore int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM subscriptions WHERE tenant_id=$1`, tenantID).Scan(&subsBefore)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/offers", token, map[string]any{
		"lead_id": leadID, "offer_name": "Growth Launch", "plan_code": "growth",
		"original_price": 5000, "offered_price": 4000, "billing_frequency": "monthly",
		"trial_duration_days": 14, "user_count": 10, "branch_count": 2,
		"additional_modules": []string{"Employee management"}, "valid_until": "2027-01-31",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create offer: %d %s", resp.StatusCode, body)
	}
	offer := dataMap(t, body)
	offerID := offer["id"].(string)
	if num(offer["discount_amount"]) != 1000 || num(offer["discount_percentage"]) != 20 || offer["status"] != "draft" {
		t.Fatalf("offer discount math wrong: %s", body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/offers", token, map[string]any{
		"lead_id": leadID, "offer_name": "Second Offer", "original_price": 3000, "offered_price": 3000,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("second offer: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/offers/"+offerID+"/status", token, map[string]any{"status": "sent"})
	if resp.StatusCode != http.StatusOK || dataMap(t, body)["sent_at"] == nil {
		t.Fatalf("send offer: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/offers/"+offerID+"/status", token, map[string]any{"status": "accepted"})
	if resp.StatusCode != http.StatusOK || dataMap(t, body)["status"] != "accepted" {
		t.Fatalf("accept offer: %d %s", resp.StatusCode, body)
	}
	var subsAfter int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM subscriptions WHERE tenant_id=$1`, tenantID).Scan(&subsAfter)
	if subsBefore != subsAfter {
		t.Fatalf("accepting an offer changed subscriptions: before=%d after=%d", subsBefore, subsAfter)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/leads/"+leadID, token, nil)
	afterOffer := dataMap(t, body)
	if afterOffer["status_code"] == "converted" {
		t.Fatal("accepting an offer must not convert the lead automatically")
	}
	if _, ok := afterOffer["milestones"].(map[string]any)["offer_accepted"]; !ok {
		t.Fatalf("offer_accepted milestone missing: %v", afterOffer["milestones"])
	}
	if len(afterOffer["offers"].([]any)) != 2 {
		t.Fatalf("expected 2 offers on lead")
	}

	// Follow-ups: today/overdue/upcoming/completed and no-next-action.
	now := time.Now()
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/follow-ups", token, map[string]any{
		"lead_id": leadID, "type": "phone_call", "title": "Call after offer", "due_at": now.Add(-2 * time.Hour).Format(time.RFC3339),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create overdue followup: %d %s", resp.StatusCode, body)
	}
	overdueID := dataMap(t, body)["id"].(string)
	upcomingDue := now.Add(48 * time.Hour)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/follow-ups", token, map[string]any{
		"lead_id": leadID, "type": "email", "title": "Send proposal", "due_at": upcomingDue.Format(time.RFC3339),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create upcoming followup: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/follow-ups?view=overdue", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), overdueID) {
		t.Fatalf("overdue followups missing: %s", body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/follow-ups?view=upcoming", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Send proposal") {
		t.Fatalf("upcoming followups missing: %s", body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/follow-ups/"+overdueID+"/complete", token, map[string]any{"outcome": "Left voicemail"})
	if resp.StatusCode != http.StatusOK || dataMap(t, body)["status"] != "completed" {
		t.Fatalf("complete followup: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/follow-ups?view=no_next_action", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), lead2ID) {
		t.Fatalf("leads without next action missing lead2: %s", body)
	}

	// Meetings and automatic follow-up creation after completion.
	meetingDate := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/meetings", token, map[string]any{
		"lead_id": leadID, "title": "Product demo", "meeting_date": meetingDate, "start_time": "11:00",
		"duration_minutes": 45, "platform": "Google Meet", "meeting_url": "https://meet.test/abc",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create meeting: %d %s", resp.StatusCode, body)
	}
	meetingID := dataMap(t, body)["id"].(string)
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/leads/"+leadID, token, nil)
	if dataMap(t, body)["status_code"] != "meeting_scheduled" {
		t.Fatalf("lead not moved to meeting_scheduled: %s", body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/meetings/"+meetingID+"/complete", token, map[string]any{
		"outcome": "interested", "notes": "Liked production module", "next_action": "Send trial",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("complete meeting: %d %s", resp.StatusCode, body)
	}
	meetingResult := dataMap(t, body)
	if meetingResult["follow_up"] == nil {
		t.Fatalf("meeting completion did not create follow-up: %s", body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/leads/"+leadID, token, nil)
	afterMeeting := dataMap(t, body)
	if afterMeeting["status_code"] != "demo_completed" {
		t.Fatalf("lead status after demo = %v", afterMeeting["status_code"])
	}
	if _, ok := afterMeeting["milestones"].(map[string]any)["demo_completed"]; !ok {
		t.Fatalf("demo_completed milestone missing: %v", afterMeeting["milestones"])
	}

	// Reply stops automation and records milestone.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+leadID+"/reply", token, map[string]any{"notes": "Please share pricing"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reply: %d %s", resp.StatusCode, body)
	}
	if dataMap(t, body)["replied_at"] == nil {
		t.Fatalf("reply did not set replied_at")
	}

	// Conversion links the existing tenant and never creates an organization.
	var tenantsBefore int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM tenants`).Scan(&tenantsBefore)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+leadID+"/convert", token, map[string]any{
		"tenant_id": tenantID, "plan_code": "starter", "subscription_value": 1499,
		"payment_status": "paid", "acquisition_source": "Tiruppur Expo", "notes": "Signed after demo",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("convert lead: %d %s", resp.StatusCode, body)
	}
	converted := dataMap(t, body)
	if converted["status_code"] != "converted" || converted["converted_at"] == nil || converted["conversion_tenant_id"] != tenantID {
		t.Fatalf("conversion fields wrong: %s", body)
	}
	milestones := converted["milestones"].(map[string]any)
	if milestones["account_created"] == nil || milestones["first_payment_received"] == nil {
		t.Fatalf("conversion milestones missing: %v", milestones)
	}
	conv := converted["conversion"].(map[string]any)
	if conv["tenant_id"] != tenantID || conv["plan_code"] != "starter" || num(conv["subscription_value"]) != 1499 {
		t.Fatalf("conversion record wrong: %v", conv)
	}
	var tenantsAfter, conversionCount int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM tenants`).Scan(&tenantsAfter)
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM crm_conversions WHERE lead_id=$1`, leadID).Scan(&conversionCount)
	if tenantsBefore != tenantsAfter {
		t.Fatalf("conversion created a tenant: before=%d after=%d", tenantsBefore, tenantsAfter)
	}
	if conversionCount != 1 {
		t.Fatalf("conversion count = %d, want 1", conversionCount)
	}
	// Linking a second tenant to the same lead is rejected.
	other := env.register(t, "other-tenant@sewio.test", "SuperSecret123", "Other", "Other Works")
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+leadID+"/convert", token, map[string]any{
		"tenant_id": other.Data.ActiveTenant.ID, "payment_status": "pending",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("re-convert to different tenant = %d, want 422", resp.StatusCode)
	}

	// Overview, filters, export and audit trail.
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/overview?city=Tiruppur", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("overview: %d %s", resp.StatusCode, body)
	}
	overview := dataMap(t, body)
	kpis := overview["kpis"].(map[string]any)
	if num(kpis["total_leads"]) < 1 || num(kpis["converted_customers"]) < 1 || num(kpis["revenue_attributed"]) != 1499 {
		t.Fatalf("overview kpis wrong: %v", kpis)
	}
	if len(overview["leads_by_city"].([]any)) == 0 || len(overview["leads_by_stage"].([]any)) == 0 {
		t.Fatalf("overview breakdowns missing: %v", overview)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/filter-options", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Tiruppur") {
		t.Fatalf("filter options: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/reports/export?format=csv&city=Tiruppur", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/csv") || !strings.Contains(string(body), "Lifecycle Garments") {
		t.Fatalf("csv export: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/audit-logs", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "crm.lead_status_changed") || !strings.Contains(string(body), "crm.lead_converted") {
		t.Fatalf("audit logs missing lead actions: %s", body)
	}
}

type crmFakeSender struct {
	mu   sync.Mutex
	msgs []notify.Message
}

func (f *crmFakeSender) Channel() string { return "email" }

func (f *crmFakeSender) Send(ctx context.Context, m notify.Message) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, m)
	return "fake-" + itoa(len(f.msgs)), nil
}

func (f *crmFakeSender) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.msgs)
}

func TestCRMCampaignSequencesSuppressionAndReminders(t *testing.T) {
	env, token, _, adminEmail := crmSetup(t)
	ist, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	realNow := time.Now().In(ist)
	// Start in the future at 10:00 IST so activation timestamps are already due
	// and we are outside default quiet hours (20:00-08:00).
	current := time.Date(realNow.Year(), realNow.Month(), realNow.Day()+1, 10, 0, 0, 0, ist)

	leadIDs := map[string]string{}
	for _, key := range []string{"A", "B", "C", "D"} {
		lead := createTestLead(t, env, token, map[string]any{
			"company_name": key + " Garments", "contact_name": "Contact " + key,
			"email": strings.ToLower(key) + "@sequence.test", "city": "Tiruppur",
			"business_category": "Garment Manufacturer",
		})
		leadIDs[key] = lead["id"].(string)
	}
	// Suppress D before activation.
	resp, body := env.do(t, http.MethodPost, "/api/v1/platform/crm/suppressions", token, map[string]any{
		"email": "d@sequence.test", "reason": "unsubscribe", "lead_id": leadIDs["D"],
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("suppress lead D: %d %s", resp.StatusCode, body)
	}

	// Email templates: list defaults, create custom, preview with dynamic variables.
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/email-templates", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "introduction") || !strings.Contains(string(body), "custom_offer") {
		t.Fatalf("email templates: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/email-templates", token, map[string]any{
		"key": "custom_checkin", "name": "Custom check-in", "category": "sequence",
		"subject": "Hello {{contact_name}} from Sewio", "body": "Hi {{contact_name}}, how is {{company_name}}? {{sewio_website}}",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create template: %d %s", resp.StatusCode, body)
	}
	templateID := dataMap(t, body)["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/email-templates/"+templateID+"/preview", token, map[string]any{
		"lead_id": leadIDs["A"],
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview template: %d %s", resp.StatusCode, body)
	}
	preview := dataMap(t, body)
	if preview["subject"] != "Hello Contact A from Sewio" || !strings.Contains(preview["body"].(string), "A Garments") {
		t.Fatalf("template preview variables not rendered: %v", preview)
	}
	// Test email fails cleanly when no email provider is configured.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/email-templates/"+templateID+"/test", token, map[string]any{"to": "test@sewio.test"})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("test email without provider = %d, want 503", resp.StatusCode)
	}

	// Create campaign as draft: never sends on creation.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Prospect sequence", "description": "Default follow-ups",
		"lead_ids": []string{leadIDs["A"], leadIDs["B"], leadIDs["C"], leadIDs["D"]},
		"steps": []map[string]any{
			{"step_no": 1, "day_offset": 0, "template_key": "introduction"},
			{"step_no": 2, "day_offset": 3, "template_key": "follow_up_1"},
			{"step_no": 3, "day_offset": 7, "template_key": "follow_up_2"},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create campaign: %d %s", resp.StatusCode, body)
	}
	campaign := dataMap(t, body)
	campaignID := campaign["id"].(string)
	if campaign["status"] != "draft" || len(campaign["recipients"].([]any)) != 4 || len(campaign["email_logs"].([]any)) != 0 {
		t.Fatalf("draft campaign incorrect: %s", body)
	}
	sender := &crmFakeSender{}
	worker := crm.NewWorker(env.pool, crm.WithSender(sender), crm.WithBaseURL("http://localhost:5173"),
		crm.WithNow(func() time.Time { return current }))
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker before activation: %v", err)
	}
	if sender.count() != 0 {
		t.Fatalf("draft campaign sent %d emails before activation", sender.count())
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns/"+campaignID+"/activate", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate campaign: %d %s", resp.StatusCode, body)
	}
	activated := dataMap(t, body)
	if activated["status"] != "active" || activated["approved_by"] == nil || len(activated["email_logs"].([]any)) != 0 {
		t.Fatalf("activation should not send immediately: %s", body)
	}

	// Worker sends day 0 to A, B, C; D is suppressed.
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker day 0: %v", err)
	}
	if sender.count() != 3 {
		t.Fatalf("day 0 sent %d emails, want 3: %+v", sender.count(), sender.msgs)
	}
	for _, m := range sender.msgs {
		if m.To == "d@sequence.test" {
			t.Fatal("email sent to suppressed lead D")
		}
		if !strings.Contains(m.Body, "unsubscribe") {
			t.Fatalf("email missing unsubscribe footer: %s", m.Body)
		}
	}
	// Idempotency: running again does not duplicate sends.
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker duplicate run: %v", err)
	}
	if sender.count() != 3 {
		t.Fatalf("duplicate emails sent: count=%d, want 3", sender.count())
	}
	// D's recipient was suppressed by the worker.
	var dStatus, dReason string
	_ = env.pool.QueryRow(t.Context(), `
		SELECT status, COALESCE(stop_reason,'') FROM crm_campaign_recipients
		WHERE campaign_id=$1 AND lead_id=$2`, campaignID, leadIDs["D"]).Scan(&dStatus, &dReason)
	if dStatus != "suppressed" {
		t.Fatalf("lead D recipient status = %s (%s), want suppressed", dStatus, dReason)
	}

	// Reply stops A's sequence.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+leadIDs["A"]+"/reply", token, map[string]any{"notes": "Interested"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("lead A reply status = %d", resp.StatusCode)
	}
	current = current.AddDate(0, 0, 4) // day 3 step due
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker day 3: %v", err)
	}
	if sender.count() != 5 {
		t.Fatalf("day 3 sent total %d, want 5 (B and C only)", sender.count())
	}
	for _, m := range sender.msgs[3:] {
		if m.To == "a@sequence.test" || !strings.Contains(m.Subject, "Following up") {
			t.Fatalf("unexpected day 3 email: to=%s subject=%s", m.To, m.Subject)
		}
	}
	// Mark B not interested: stops B's sequence.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+leadIDs["B"]+"/status", token, map[string]any{"status_code": "not_interested", "reason": "No budget"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("lead B status = %d", resp.StatusCode)
	}
	current = current.AddDate(0, 0, 4) // day 7 step due
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker day 7: %v", err)
	}
	if sender.count() != 6 {
		t.Fatalf("day 7 sent total %d, want 6 (C only)", sender.count())
	}
	if sender.msgs[5].To != "c@sequence.test" {
		t.Fatalf("day 7 email sent to %s, want c@sequence.test", sender.msgs[5].To)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/campaigns/"+campaignID, token, nil)
	if dataMap(t, body)["status"] != "completed" {
		t.Fatalf("campaign should complete after all recipients finish: %s", body)
	}

	// Public unsubscribe link suppresses the lead and stops future sends.
	var unsubToken string
	if err := env.pool.QueryRow(t.Context(), `SELECT token FROM crm_unsubscribes WHERE email='c@sequence.test'`).Scan(&unsubToken); err != nil {
		t.Fatalf("unsubscribe token: %v", err)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/crm/unsubscribe/"+unsubToken, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "unsubscribed") {
		t.Fatalf("public unsubscribe: %d %s", resp.StatusCode, body)
	}
	var optedOut bool
	_ = env.pool.QueryRow(t.Context(), `SELECT email_opt_out FROM crm_leads WHERE id=$1`, leadIDs["C"]).Scan(&optedOut)
	if !optedOut {
		t.Fatal("unsubscribe did not mark lead opt-out")
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Post opt-out", "lead_ids": []string{leadIDs["C"]},
		"steps": []map[string]any{{"step_no": 1, "day_offset": 0, "template_key": "introduction"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create post opt-out campaign: %d %s", resp.StatusCode, body)
	}
	campaign2 := dataMap(t, body)["id"].(string)
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns/"+campaign2+"/activate", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate campaign2: %d", resp.StatusCode)
	}
	current = current.AddDate(0, 0, 1)
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker opt-out: %v", err)
	}
	if sender.count() != 6 {
		t.Fatalf("opted-out lead received an email: count=%d", sender.count())
	}

	// Pause/resume individual sequence and meeting pause.
	extra := map[string]string{}
	for _, key := range []string{"F", "G", "H"} {
		lead := createTestLead(t, env, token, map[string]any{
			"company_name": key + " Garments", "contact_name": "Contact " + key,
			"email": strings.ToLower(key) + "@pause.test", "city": "Erode", "business_category": "Textile",
		})
		extra[key] = lead["id"].(string)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Pause test", "lead_ids": []string{extra["F"], extra["G"], extra["H"]},
		"steps": []map[string]any{{"step_no": 1, "day_offset": 0, "template_key": "introduction"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create pause campaign: %d %s", resp.StatusCode, body)
	}
	pauseCampaign := dataMap(t, body)["id"].(string)
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns/"+pauseCampaign+"/activate", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate pause campaign: %d", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+extra["F"]+"/sequence", token, map[string]any{"action": "pause", "reason": "Hold"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pause F = %d", resp.StatusCode)
	}
	meetingDate := current.AddDate(0, 0, 1).Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/meetings", token, map[string]any{
		"lead_id": extra["G"], "title": "Demo G", "meeting_date": meetingDate, "start_time": "15:00",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("meeting G: %d %s", resp.StatusCode, body)
	}
	current = current.AddDate(0, 0, 1)
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker pause test: %v", err)
	}
	if sender.count() != 7 || sender.msgs[6].To != "h@pause.test" {
		t.Fatalf("expected only H to receive email, count=%d", sender.count())
	}
	var fStatus, gReason string
	_ = env.pool.QueryRow(t.Context(), `SELECT status FROM crm_campaign_recipients WHERE campaign_id=$1 AND lead_id=$2`, pauseCampaign, extra["F"]).Scan(&fStatus)
	_ = env.pool.QueryRow(t.Context(), `SELECT stop_reason FROM crm_campaign_recipients WHERE campaign_id=$1 AND lead_id=$2`, pauseCampaign, extra["G"]).Scan(&gReason)
	if fStatus != "paused" || gReason != "meeting_scheduled" {
		t.Fatalf("pause states wrong: F=%s G=%s", fStatus, gReason)
	}
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+extra["F"]+"/sequence", token, map[string]any{"action": "resume"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resume F = %d", resp.StatusCode)
	}
	current = current.Add(5 * time.Minute)
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker resume F: %v", err)
	}
	if sender.count() != 8 || sender.msgs[7].To != "f@pause.test" {
		t.Fatalf("expected F to receive email after resume, count=%d", sender.count())
	}
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker meeting still paused: %v", err)
	}
	if sender.count() != 8 {
		t.Fatalf("meeting-paused G received email: count=%d", sender.count())
	}
	// After the meeting time has passed, resuming the sequence delivers the email.
	current = current.Add(6 * time.Hour) // 16:00 IST, after the 15:00 meeting
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/leads/"+extra["G"]+"/sequence", token, map[string]any{"action": "resume"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resume G = %d", resp.StatusCode)
	}
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker resume G: %v", err)
	}
	if sender.count() != 9 || sender.msgs[8].To != "g@pause.test" {
		t.Fatalf("expected G after resume, count=%d", sender.count())
	}

	// Quiet hours delay sending until the window ends.
	quietLead := createTestLead(t, env, token, map[string]any{
		"company_name": "Quiet Garments", "contact_name": "Quiet", "email": "quiet@pause.test", "city": "Erode",
	})
	quietID := quietLead["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Quiet test", "lead_ids": []string{quietID}, "quiet_hours_start": 20, "quiet_hours_end": 8,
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
	current = time.Date(current.Year(), current.Month(), current.Day(), 22, 30, 0, 0, ist)
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker quiet hours: %v", err)
	}
	if sender.count() != 9 {
		t.Fatalf("email sent during quiet hours: count=%d", sender.count())
	}
	current = time.Date(current.Year(), current.Month(), current.Day()+1, 9, 0, 0, 0, ist)
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker after quiet hours: %v", err)
	}
	if sender.count() != 10 || sender.msgs[9].To != "quiet@pause.test" {
		t.Fatalf("expected quiet lead email after quiet hours, count=%d", sender.count())
	}

	// Daily sending limit.
	limitIDs := []string{}
	for _, key := range []string{"L1", "L2"} {
		lead := createTestLead(t, env, token, map[string]any{
			"company_name": key + " Garments", "contact_name": key,
			"email": strings.ToLower(key) + "@limit.test", "city": "Erode",
		})
		limitIDs = append(limitIDs, lead["id"].(string))
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Limit test", "lead_ids": limitIDs, "daily_limit": 1,
		"steps": []map[string]any{{"step_no": 1, "day_offset": 0, "template_key": "introduction"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create limit campaign: %d %s", resp.StatusCode, body)
	}
	limitCampaign := dataMap(t, body)["id"].(string)
	resp, _ = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns/"+limitCampaign+"/activate", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate limit campaign = %d", resp.StatusCode)
	}
	current = time.Date(current.Year(), current.Month(), current.Day()+1, 10, 0, 0, 0, ist)
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker limit 1: %v", err)
	}
	if sender.count() != 11 {
		t.Fatalf("daily limit did not allow first send: count=%d", sender.count())
	}
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker limit 2: %v", err)
	}
	if sender.count() != 11 {
		t.Fatalf("daily limit exceeded: count=%d", sender.count())
	}
	current = current.AddDate(0, 0, 1)
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker limit next day: %v", err)
	}
	if sender.count() != 12 {
		t.Fatalf("daily limit did not reset next day: count=%d", sender.count())
	}

	// Cancelling a campaign stops recipients.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "Cancel test", "lead_ids": []string{leadIDs["B"]},
		"steps": []map[string]any{{"step_no": 1, "day_offset": 0, "template_key": "introduction"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create cancel campaign: %d %s", resp.StatusCode, body)
	}
	cancelCampaign := dataMap(t, body)["id"].(string)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns/"+cancelCampaign+"/cancel", token, map[string]any{"reason": "No longer needed"})
	if resp.StatusCode != http.StatusOK || dataMap(t, body)["status"] != "cancelled" {
		t.Fatalf("cancel campaign: %d %s", resp.StatusCode, body)
	}

	// Reminder emails to platform admins, deduplicated.
	baseline := sender.count()
	upcomingDue := current.Add(2 * time.Hour).Format(time.RFC3339)
	overdueDue := current.Add(-1 * time.Hour).Format(time.RFC3339)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/follow-ups", token, map[string]any{
		"lead_id": extra["F"], "type": "email", "title": "Reminder upcoming", "due_at": upcomingDue,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create reminder followup: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/follow-ups", token, map[string]any{
		"lead_id": extra["F"], "type": "phone_call", "title": "Reminder overdue", "due_at": overdueDue,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create overdue reminder followup: %d %s", resp.StatusCode, body)
	}
	if err := worker.ProcessRemindersOnce(t.Context()); err != nil {
		t.Fatalf("process reminders: %v", err)
	}
	if sender.count() != baseline+2 {
		t.Fatalf("expected 2 reminder emails, got %d", sender.count()-baseline)
	}
	reminders := sender.msgs[baseline:]
	foundUpcoming, foundOverdue := false, false
	for _, m := range reminders {
		if m.To != adminEmail {
			t.Fatalf("reminder went to %s, want %s", m.To, adminEmail)
		}
		if strings.Contains(m.Subject, "Upcoming follow-up") {
			foundUpcoming = true
		}
		if strings.Contains(m.Subject, "Overdue follow-up") {
			foundOverdue = true
		}
	}
	if !foundUpcoming || !foundOverdue {
		t.Fatalf("missing reminder kinds: %v", reminders)
	}
	if err := worker.ProcessRemindersOnce(t.Context()); err != nil {
		t.Fatalf("process reminders again: %v", err)
	}
	if sender.count() != baseline+2 {
		t.Fatalf("duplicate reminders sent: %d", sender.count()-baseline)
	}

	// Bounce handling suppresses the lead and stops future sends.
	var sentLogID string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT id::text FROM crm_email_logs WHERE lead_id=$1 AND status='sent' ORDER BY created_at DESC LIMIT 1`, quietID).Scan(&sentLogID); err != nil {
		t.Fatalf("find sent log: %v", err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/email-logs/"+sentLogID+"/bounce", token, map[string]any{"reason": "Mailbox unavailable"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bounce log: %d %s", resp.StatusCode, body)
	}
	var bouncedLead bool
	_ = env.pool.QueryRow(t.Context(), `SELECT email_bounced FROM crm_leads WHERE id=$1`, quietID).Scan(&bouncedLead)
	if !bouncedLead {
		t.Fatal("bounce did not mark lead email_bounced")
	}
	beforeBounceCampaign := sender.count()
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/crm/campaigns", token, map[string]any{
		"name": "After bounce", "lead_ids": []string{quietID},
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
	current = current.AddDate(0, 0, 1)
	if err := worker.ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker bounce: %v", err)
	}
	if sender.count() != beforeBounceCampaign {
		// A new reminder for a previously upcoming follow-up may have become
		// overdue as the test clock advanced; no email may go to the bounced lead.
		for _, m := range sender.msgs[beforeBounceCampaign:] {
			if m.To == "quiet@pause.test" {
				t.Fatalf("bounced lead received another email: %+v", m)
			}
		}
	}
	var bounceRecipientStatus string
	_ = env.pool.QueryRow(t.Context(), `
		SELECT status FROM crm_campaign_recipients
		WHERE campaign_id=$1 AND lead_id=$2`, bounceCampaign, quietID).Scan(&bounceRecipientStatus)
	if bounceRecipientStatus != "suppressed" {
		t.Fatalf("bounced campaign recipient status = %s, want suppressed", bounceRecipientStatus)
	}
	// Email logs are recorded with delivery/failure information.
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/crm/email-logs?status=bounced", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), sentLogID) {
		t.Fatalf("email logs missing bounced record: %s", body)
	}
}
