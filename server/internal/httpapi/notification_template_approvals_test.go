package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/sewio/sewio/internal/config"
	"github.com/sewio/sewio/internal/notify"
)

func notificationTenantPlan(t *testing.T, env *testEnv, tenantID string) string {
	t.Helper()
	var code string
	if err := env.pool.QueryRow(context.Background(), `
		SELECT p.code FROM subscriptions s JOIN plans p ON p.id=s.plan_id
		WHERE s.tenant_id=$1 ORDER BY s.created_at DESC LIMIT 1`, tenantID).Scan(&code); err != nil {
		t.Fatalf("resolve tenant plan: %v", err)
	}
	return code
}

func TestNotificationTemplateApprovalWorkflowAndPlanEnforcement(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	ctx := context.Background()
	owner := env.register(t, "approval-owner@test.example", "SuperSecret123", "Approval Owner", "Approval Works")
	admin := env.register(t, "approval-admin@test.example", "SuperSecret123", "Approval Admin", "Approval Platform")
	if _, err := env.pool.Exec(ctx, `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("platform admin: %v", err)
	}
	ownerToken, adminToken := owner.Data.SessionToken, admin.Data.SessionToken
	tenantID := owner.Data.ActiveTenant.ID
	planCode := notificationTenantPlan(t, env, tenantID)
	// Restore the shared plan's template entitlement to its default after this test.
	t.Cleanup(func() {
		_, _ = env.pool.Exec(context.Background(), `
			UPDATE plan_entitlements SET enabled=TRUE
			WHERE feature_key=$1 AND plan_id=(SELECT id FROM plans WHERE code=$2)`,
			notificationTemplateCustomizationFeature, planCode)
	})

	// Plan entitlement defaults to enabled for existing plans and is visible to the organization.
	resp, body := env.do(t, http.MethodGet, "/api/v1/settings/notifications", ownerToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get org settings: %d %s", resp.StatusCode, body)
	}
	var settings struct {
		Data struct {
			TemplateEditingAllowed bool             `json:"template_editing_allowed"`
			TemplateEditingFeature string           `json:"template_editing_feature"`
			OrganizationTemplates  []map[string]any `json:"organization_templates"`
			TemplateChanges        []map[string]any `json:"template_changes"`
		} `json:"data"`
	}
	notifJSON(t, body, &settings)
	if !settings.Data.TemplateEditingAllowed || settings.Data.TemplateEditingFeature != notificationTemplateCustomizationFeature {
		t.Fatalf("template editing not enabled by default: %s", body)
	}

	// Admin submits a change; nothing goes live until Super Admin approves it.
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/customer.created/template", ownerToken, map[string]any{
		"subject": "Pending Subject {{customer_name}}", "html_body": "<p>Pending {{customer_name}}</p>", "text_body": "Pending {{customer_name}}",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("submit template change: %d %s", resp.StatusCode, body)
	}
	var submitted struct {
		Data struct {
			Status   string `json:"status"`
			ChangeID string `json:"change_id"`
		} `json:"data"`
	}
	notifJSON(t, body, &submitted)
	if submitted.Data.Status != "pending_approval" || submitted.Data.ChangeID == "" {
		t.Fatalf("unexpected submit response: %s", body)
	}
	changeID := submitted.Data.ChangeID
	var liveCount, pendingCount int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM organization_notification_templates WHERE tenant_id=$1 AND event_key='customer.created'`, tenantID).Scan(&liveCount); err != nil {
		t.Fatalf("count live overrides: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM organization_notification_template_changes WHERE tenant_id=$1 AND event_key='customer.created' AND status='pending'`, tenantID).Scan(&pendingCount); err != nil {
		t.Fatalf("count pending changes: %v", err)
	}
	if liveCount != 0 || pendingCount != 1 {
		t.Fatalf("pending change must not go live: live=%d pending=%d", liveCount, pendingCount)
	}
	// Preview without draft overrides still uses the global template before approval.
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/notifications/preview/customer.created", ownerToken, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview before approval: %d %s", resp.StatusCode, body)
	}
	var preview struct {
		Data struct {
			TemplateSubject string `json:"template_subject"`
		} `json:"data"`
	}
	notifJSON(t, body, &preview)
	if preview.Data.TemplateSubject == "Pending Subject {{customer_name}}" {
		t.Fatalf("pending change reflected before approval: %s", body)
	}

	// Resubmitting updates the same pending request rather than adding a duplicate.
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/customer.created/template", ownerToken, map[string]any{
		"subject": "Pending Subject v2 {{customer_name}}", "html_body": "<p>Pending v2 {{customer_name}}</p>", "text_body": "Pending v2 {{customer_name}}",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resubmit template change: %d %s", resp.StatusCode, body)
	}
	var resubmitted struct {
		Data struct {
			ChangeID string `json:"change_id"`
		} `json:"data"`
	}
	notifJSON(t, body, &resubmitted)
	if resubmitted.Data.ChangeID != changeID {
		t.Fatalf("resubmit created new pending change: got %s want %s", resubmitted.Data.ChangeID, changeID)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM organization_notification_template_changes WHERE tenant_id=$1 AND status='pending'`, tenantID).Scan(&pendingCount); err != nil || pendingCount != 1 {
		t.Fatalf("pending count after resubmit = %d err=%v, want 1", pendingCount, err)
	}

	// Only platform admins can review changes.
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/notifications/template-changes?status=pending", ownerToken, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin list template changes = %d %s, want 403", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/notifications/template-changes?status=pending", adminToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), changeID) || !strings.Contains(string(body), "Approval Works") {
		t.Fatalf("admin list template changes: %d %s", resp.StatusCode, body)
	}

	// Approve applies the live override and preserves review metadata.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/notifications/template-changes/"+changeID+"/approve", adminToken, map[string]any{"review_note": "Looks good"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"approved"`) {
		t.Fatalf("approve template change: %d %s", resp.StatusCode, body)
	}
	var liveSubject, changeStatus, reviewNote, reviewer string
	var applied bool
	if err := env.pool.QueryRow(ctx, `
		SELECT subject FROM organization_notification_templates
		WHERE tenant_id=$1 AND event_key='customer.created'`, tenantID).Scan(&liveSubject); err != nil {
		t.Fatalf("load applied override: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT status, COALESCE(review_note,''), COALESCE(reviewed_by::text,''), applied_at IS NOT NULL
		FROM organization_notification_template_changes WHERE id=$1`, changeID).Scan(&changeStatus, &reviewNote, &reviewer, &applied); err != nil {
		t.Fatalf("load reviewed change: %v", err)
	}
	if liveSubject != "Pending Subject v2 {{customer_name}}" || changeStatus != "approved" || reviewNote != "Looks good" || reviewer != admin.Data.User.ID || !applied {
		t.Fatalf("approved change state wrong: subject=%q status=%s note=%q reviewer=%s applied=%v", liveSubject, changeStatus, reviewNote, reviewer, applied)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/notifications/preview/customer.created", ownerToken, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview after approval: %d %s", resp.StatusCode, body)
	}
	notifJSON(t, body, &preview)
	if preview.Data.TemplateSubject != "Pending Subject v2 {{customer_name}}" {
		t.Fatalf("approved change not reflected in preview: %s", body)
	}

	// A subsequent change can be rejected without altering the live approved override.
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/customer.created/template", ownerToken, map[string]any{
		"subject": "Rejected Subject {{customer_name}}", "html_body": "<p>Rejected {{customer_name}}</p>", "text_body": "Rejected {{customer_name}}",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("submit rejected change: %d %s", resp.StatusCode, body)
	}
	var rejectedSub struct {
		Data struct {
			ChangeID string `json:"change_id"`
		} `json:"data"`
	}
	notifJSON(t, body, &rejectedSub)
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/notifications/template-changes/"+rejectedSub.Data.ChangeID+"/reject", adminToken, map[string]any{"review_note": "Use global copy"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"rejected"`) {
		t.Fatalf("reject template change: %d %s", resp.StatusCode, body)
	}
	if err := env.pool.QueryRow(ctx, `SELECT subject FROM organization_notification_templates WHERE tenant_id=$1 AND event_key='customer.created'`, tenantID).Scan(&liveSubject); err != nil || liveSubject != "Pending Subject v2 {{customer_name}}" {
		t.Fatalf("rejected change altered live override: %q err=%v", liveSubject, err)
	}

	// Reset also requires approval and only then removes the live override.
	resp, body = env.do(t, http.MethodDelete, "/api/v1/settings/notifications/events/customer.created/template", ownerToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"action":"reset"`) {
		t.Fatalf("submit template reset: %d %s", resp.StatusCode, body)
	}
	var resetSub struct {
		Data struct {
			ChangeID string `json:"change_id"`
		} `json:"data"`
	}
	notifJSON(t, body, &resetSub)
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM organization_notification_templates WHERE tenant_id=$1 AND event_key='customer.created'`, tenantID).Scan(&liveCount); err != nil || liveCount != 1 {
		t.Fatalf("pending reset applied before approval: live=%d err=%v", liveCount, err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/notifications/template-changes/"+resetSub.Data.ChangeID+"/approve", adminToken, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve template reset: %d %s", resp.StatusCode, body)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM organization_notification_templates WHERE tenant_id=$1 AND event_key='customer.created'`, tenantID).Scan(&liveCount); err != nil || liveCount != 0 {
		t.Fatalf("approved reset did not remove override: live=%d err=%v", liveCount, err)
	}

	// Invalid template variables never create a pending request.
	var beforeChanges int
	_ = env.pool.QueryRow(ctx, `SELECT count(*) FROM organization_notification_template_changes WHERE tenant_id=$1`, tenantID).Scan(&beforeChanges)
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/customer.created/template", ownerToken, map[string]any{
		"subject": "Bad {{unknown_variable}}", "html_body": "<p>{{unknown_variable}}</p>", "text_body": "Bad",
	})
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("invalid template change accepted: %s", body)
	}
	var afterChanges int
	_ = env.pool.QueryRow(ctx, `SELECT count(*) FROM organization_notification_template_changes WHERE tenant_id=$1`, tenantID).Scan(&afterChanges)
	if afterChanges != beforeChanges {
		t.Fatalf("invalid template change was queued: before=%d after=%d", beforeChanges, afterChanges)
	}

	// Super Admin plan entitlement: disabling blocks new requests and resets immediately.
	resp, body = env.do(t, http.MethodPut, "/api/v1/platform/plans/"+planCode+"/entitlements/"+notificationTemplateCustomizationFeature, adminToken, map[string]any{
		"enabled": false, "limit_value": nil, "enforcement": "block",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable plan template entitlement: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/notifications", ownerToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get org settings with disabled plan: %d %s", resp.StatusCode, body)
	}
	notifJSON(t, body, &settings)
	if settings.Data.TemplateEditingAllowed {
		t.Fatalf("template_editing_allowed remained true after plan disable: %s", body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/customer.created/template", ownerToken, map[string]any{
		"subject": "Blocked Subject", "html_body": "<p>Blocked</p>", "text_body": "Blocked",
	})
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "PLAN_FEATURE_DISABLED") {
		t.Fatalf("plan-disabled template update = %d %s, want 403 PLAN_FEATURE_DISABLED", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/settings/notifications/events/customer.created/template", ownerToken, nil)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "PLAN_FEATURE_DISABLED") {
		t.Fatalf("plan-disabled template reset = %d %s, want 403 PLAN_FEATURE_DISABLED", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/platform/plans/"+planCode+"/entitlements/"+notificationTemplateCustomizationFeature, adminToken, map[string]any{
		"enabled": true, "limit_value": nil, "enforcement": "block",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("re-enable plan template entitlement: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/customer.created/template", ownerToken, map[string]any{
		"subject": "Enabled Again {{customer_name}}", "html_body": "<p>Enabled {{customer_name}}</p>", "text_body": "Enabled",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "pending_approval") {
		t.Fatalf("template update after plan re-enable: %d %s", resp.StatusCode, body)
	}

	// Audit trail contains request/review actions without secret material.
	var requested, approved, rejected int
	_ = env.pool.QueryRow(ctx, `SELECT count(*) FROM notification_audit_logs WHERE action='notification.organization_template_change_requested' AND tenant_id=$1`, tenantID).Scan(&requested)
	_ = env.pool.QueryRow(ctx, `SELECT count(*) FROM notification_audit_logs WHERE action='notification.organization_template_change_approved' AND tenant_id=$1`, tenantID).Scan(&approved)
	_ = env.pool.QueryRow(ctx, `SELECT count(*) FROM notification_audit_logs WHERE action='notification.organization_template_change_rejected' AND tenant_id=$1`, tenantID).Scan(&rejected)
	if requested < 4 || approved < 2 || rejected < 1 {
		t.Fatalf("unexpected template change audit counts: requested=%d approved=%d rejected=%d", requested, approved, rejected)
	}
}

func TestEnvSMTPPreferredForSalesAndCRM(t *testing.T) {
	cfg := config.Config{
		SMTPHost: "smtp.env.test", SMTPPort: "2525", SMTPUser: "smtp-user", SMTPPass: "smtp-pass", SMTPFrom: "contact@test.example",
		MailjetAPIKey: "mj-key", MailjetAPISecret: "mj-secret", MailjetFromEmail: "mj@test.example", MailjetFromName: "Sewio",
	}
	for name, sender := range map[string]notify.Sender{
		"notification_static": (&API{cfg: cfg}).notificationStaticSenders()["email"],
		"crm_test_email":      emailSenderFromConfig(cfg),
		"shared_helper":       notify.EmailSenderFromConfig(cfg),
	} {
		smtp, ok := sender.(*notify.EmailSMTP)
		if !ok || smtp.Host != "smtp.env.test" || smtp.From != "contact@test.example" || smtp.Port != "2525" {
			t.Fatalf("%s sender = %#v, want env SMTP sender", name, sender)
		}
	}
	// Notification queue resolver falls back to the same env SMTP sender used by sales/customer events.
	resolver := &notify.ProviderResolver{Fallback: (&API{cfg: cfg}).notificationStaticSenders()}
	if _, ok := resolver.Sender(context.Background(), "", "email").(*notify.EmailSMTP); !ok {
		t.Fatalf("notification queue resolver did not use env SMTP fallback")
	}
	// Mailjet remains the fallback only when SMTP is not configured.
	cfg.SMTPHost, cfg.SMTPFrom = "", ""
	if _, ok := notify.EmailSenderFromConfig(cfg).(*notify.EmailMailjet); !ok {
		t.Fatalf("Mailjet fallback not used when SMTP absent")
	}
}
