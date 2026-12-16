package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sewio/sewio/internal/scheduler"
)

func auditLogin(t *testing.T, env *testEnv, email, password string) string {
	t.Helper()
	resp, body := env.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"email": email, "password": password})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login %s: %d %s", email, resp.StatusCode, body)
	}
	var out struct {
		Data struct {
			SessionToken string `json:"session_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.Data.SessionToken == "" {
		t.Fatalf("decode login %s: %v %s", email, err, body)
	}
	return out.Data.SessionToken
}

func addAuditMemberWithRole(t *testing.T, env *testEnv, tenantID, sourceUserID, email, name, roleCode string) string {
	t.Helper()
	ctx := context.Background()
	var userID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO users (email, display_name, status, password_hash, email_verified_at)
		SELECT $1, $2, 'active', password_hash, email_verified_at FROM users WHERE id=$3
		RETURNING id::text`, email, name, sourceUserID).Scan(&userID); err != nil {
		t.Fatalf("insert user %s: %v", email, err)
	}
	var membershipID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO tenant_memberships (tenant_id, user_id, status) VALUES ($1,$2,'active') RETURNING id::text`,
		tenantID, userID).Scan(&membershipID); err != nil {
		t.Fatalf("insert membership %s: %v", email, err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO membership_roles (membership_id, role_id)
		SELECT $1, id FROM roles WHERE tenant_id=$2 AND code=$3`, membershipID, tenantID, roleCode); err != nil {
		t.Fatalf("assign role %s: %v", roleCode, err)
	}
	return userID
}

func TestOrganizationNotificationAdministrationRequiresManagePermission(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	owner := env.register(t, "notif-rbac-owner@test.example", "SuperSecret123", "Notif RBAC Owner", "Notif RBAC Works")
	tenantID := owner.Data.ActiveTenant.ID
	// Operational sales role has notifications.* (including personal
	// preference edit) but must not administer organization-wide settings.
	addAuditMemberWithRole(t, env, tenantID, owner.Data.User.ID, "notif-rbac-sales@test.example", "Sales User", "sales")
	// Manager is an organization administrator for notifications.
	addAuditMemberWithRole(t, env, tenantID, owner.Data.User.ID, "notif-rbac-manager@test.example", "Manager User", "manager")
	salesToken := auditLogin(t, env, "notif-rbac-sales@test.example", "SuperSecret123")
	managerToken := auditLogin(t, env, "notif-rbac-manager@test.example", "SuperSecret123")

	// Personal preferences remain available to sales.
	resp, body := env.do(t, http.MethodPatch, "/api/v1/notification-preferences", salesToken, map[string]any{
		"event_group": "order", "in_app": true, "email": false, "digest": false,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sales personal preference denied: %d %s", resp.StatusCode, body)
	}
	// Organization-wide configuration/history are forbidden to sales.
	for _, req := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/settings/notifications", nil},
		{http.MethodPut, "/api/v1/settings/notifications/events/customer.created", map[string]any{
			"enabled": true, "channels": []string{"in_app"}, "role_codes": []string{"sales"}, "user_ids": []string{},
		}},
		{http.MethodPut, "/api/v1/settings/notifications/customer/order.created", map[string]any{"enabled": true}},
		{http.MethodGet, "/api/v1/settings/notifications/history", nil},
		{http.MethodGet, "/api/v1/notification-rules", nil},
		{http.MethodPatch, "/api/v1/notification-rules", map[string]any{"event_key": "customer.created", "enabled": false}},
		{http.MethodGet, "/api/v1/notification-deliveries", nil},
	} {
		resp, body := env.do(t, req.method, req.path, salesToken, req.body)
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("sales %s %s = %d, want 403: %s", req.method, req.path, resp.StatusCode, body)
		}
	}
	// Manager can inspect and update organization notification settings.
	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/notifications", managerToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("manager get settings: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/customer.created", managerToken, map[string]any{
		"enabled": true, "channels": []string{"in_app"}, "role_codes": []string{"owner", "manager"}, "user_ids": []string{},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("manager update settings: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/notifications/history", managerToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("manager history: %d %s", resp.StatusCode, body)
	}
}

func TestRetentionPreservesDeliveryHistoryAndCleansOnlyOldCRMAuditRows(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	ctx := context.Background()
	owner := env.register(t, "notif-retention@test.example", "SuperSecret123", "Retention Owner", "Retention Works")
	tenantID := owner.Data.ActiveTenant.ID
	userID := owner.Data.User.ID

	// Old read notification WITH delivery history must remain so the delivery
	// and attempts are not cascade-deleted.
	var keptNotification, removedNotification string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, read_at, created_at)
		VALUES ($1,$2,'order.created','Old read with delivery','Body', now()-interval '199 days', now()-interval '200 days')
		RETURNING id::text`, tenantID, userID).Scan(&keptNotification); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO notification_deliveries
			(tenant_id, notification_id, recipient_user_id, channel, destination_ref, idempotency_key, status,
			 created_at, updated_at, sent_at, rendered_subject)
		VALUES ($1,$2,$3,'email','owner@test.example','retention-kept-1','sent', now()-interval '199 days', now(), now()-interval '199 days','Subject')`,
		tenantID, keptNotification, userID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, read_at, created_at)
		VALUES ($1,$2,'customer.created','Old read without delivery','Body', now()-interval '199 days', now()-interval '200 days')
		RETURNING id::text`, tenantID, userID).Scan(&removedNotification); err != nil {
		t.Fatal(err)
	}

	// Old CRM transient rows are cleaned according to configured retention days.
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO crm_internal_notifications (user_id, kind, title, body, status, created_at, sent_at)
		VALUES ($1,'demo_click','Old internal','Old body','sent', now()-interval '200 days', now()-interval '200 days'),
		       ($1,'demo_click','Recent internal','Recent body','sent', now(), now())`, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO crm_webhook_receipts (provider, event_key, event_type, payload, received_at)
		VALUES ('audit','audit:old-receipt','delivered','{}'::jsonb, now()-interval '100 days'),
		       ('audit','audit:recent-receipt','delivered','{}'::jsonb, now())`); err != nil {
		t.Fatal(err)
	}

	if err := scheduler.NewRetentionWorker(env.pool).ProcessOnce(ctx); err != nil {
		t.Fatalf("retention run: %v", err)
	}
	var keptNotifCount, keptDeliveryCount, removedNotifCount int
	_ = env.pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE id=$1`, keptNotification).Scan(&keptNotifCount)
	_ = env.pool.QueryRow(ctx, `SELECT count(*) FROM notification_deliveries WHERE notification_id=$1`, keptNotification).Scan(&keptDeliveryCount)
	_ = env.pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE id=$1`, removedNotification).Scan(&removedNotifCount)
	if keptNotifCount != 1 || keptDeliveryCount != 1 {
		t.Fatalf("retention deleted notification delivery history: notif=%d delivery=%d", keptNotifCount, keptDeliveryCount)
	}
	if removedNotifCount != 0 {
		t.Fatalf("old read notification without deliveries was not deleted")
	}
	var oldInternal, recentInternal, oldReceipt, recentReceipt int
	_ = env.pool.QueryRow(ctx, `SELECT count(*) FROM crm_internal_notifications WHERE title='Old internal'`).Scan(&oldInternal)
	_ = env.pool.QueryRow(ctx, `SELECT count(*) FROM crm_internal_notifications WHERE title='Recent internal'`).Scan(&recentInternal)
	_ = env.pool.QueryRow(ctx, `SELECT count(*) FROM crm_webhook_receipts WHERE event_key='audit:old-receipt'`).Scan(&oldReceipt)
	_ = env.pool.QueryRow(ctx, `SELECT count(*) FROM crm_webhook_receipts WHERE event_key='audit:recent-receipt'`).Scan(&recentReceipt)
	if oldInternal != 0 || recentInternal != 1 || oldReceipt != 0 || recentReceipt != 1 {
		t.Fatalf("CRM retention wrong: oldInternal=%d recentInternal=%d oldReceipt=%d recentReceipt=%d",
			oldInternal, recentInternal, oldReceipt, recentReceipt)
	}

	// Retention days are configurable through CRM settings (bounded validation).
	var currentValue string
	_ = env.pool.QueryRow(ctx, `SELECT value #>> '{}' FROM crm_settings WHERE key='crm_event_retention_days'`).Scan(&currentValue)
	if strings.TrimSpace(currentValue) == "" {
		t.Fatalf("CRM retention setting not seeded")
	}
}
