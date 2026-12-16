package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/sewio/sewio/internal/scheduler"
)

func phase1Login(t *testing.T, env *testEnv, email, password string) string {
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

func phase1AddMemberWithRole(t *testing.T, env *testEnv, tenantID, sourceUserID, email, name, roleCode string) string {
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

func TestPhase1OrganizationNotificationRBAC(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	owner := env.register(t, "phase1-owner@test.example", "SuperSecret123", "Phase1 Owner", "Phase1 Works")
	tenantID := owner.Data.ActiveTenant.ID
	phase1AddMemberWithRole(t, env, tenantID, owner.Data.User.ID, "phase1-sales@test.example", "Phase1 Sales", "sales")
	phase1AddMemberWithRole(t, env, tenantID, owner.Data.User.ID, "phase1-manager@test.example", "Phase1 Manager", "manager")
	ownerToken := owner.Data.SessionToken
	salesToken := phase1Login(t, env, "phase1-sales@test.example", "SuperSecret123")
	managerToken := phase1Login(t, env, "phase1-manager@test.example", "SuperSecret123")

	// Sales retains personal inbox/preferences but cannot administer organization notifications.
	resp, body := env.do(t, http.MethodPatch, "/api/v1/notification-preferences", salesToken, map[string]any{
		"event_group": "order", "in_app": true, "email": false, "digest": false,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sales personal preference denied: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/notifications", salesToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sales personal inbox denied: %d %s", resp.StatusCode, body)
	}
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

	// Manager and owner can inspect and update organization notification settings.
	for name, token := range map[string]string{"manager": managerToken, "owner": ownerToken} {
		for _, req := range []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, "/api/v1/settings/notifications", nil},
			{http.MethodPut, "/api/v1/settings/notifications/events/customer.created", map[string]any{
				"enabled": true, "channels": []string{"in_app"}, "role_codes": []string{"owner", "manager"}, "user_ids": []string{},
			}},
			{http.MethodGet, "/api/v1/settings/notifications/history", nil},
		} {
			resp, body := env.do(t, req.method, req.path, token, req.body)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("%s %s %s = %d, want 200: %s", name, req.method, req.path, resp.StatusCode, body)
			}
		}
	}
}

func TestPhase1RetentionSafetyAndAuditCompatibility(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	ctx := context.Background()
	owner := env.register(t, "phase1-retention@test.example", "SuperSecret123", "Phase1 Retention", "Phase1 Retention Works")
	tenantID := owner.Data.ActiveTenant.ID
	userID := owner.Data.User.ID

	// 1) Old read notification WITH delivery + attempt history must remain intact.
	var keptNotification, keptDelivery string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, read_at, created_at)
		VALUES ($1,$2,'order.created','Old read with delivery','Body', now()-interval '199 days', now()-interval '200 days')
		RETURNING id::text`, tenantID, userID).Scan(&keptNotification); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO notification_deliveries
			(tenant_id, notification_id, recipient_user_id, channel, destination_ref, idempotency_key, status,
			 created_at, updated_at, sent_at, rendered_subject)
		VALUES ($1,$2,$3,'email','owner@test.example','phase1-kept-1','sent', now()-interval '199 days', now(), now()-interval '199 days','Subject')
		RETURNING id::text`, tenantID, keptNotification, userID).Scan(&keptDelivery); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO notification_delivery_attempts (delivery_id, attempt, status, provider, created_at)
		VALUES ($1,1,'sent','smtp', now()-interval '199 days')`, keptDelivery); err != nil {
		t.Fatal(err)
	}
	// 2) Old read notification with no delivery is safe to purge.
	var oldReadNoDelivery string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, read_at, created_at)
		VALUES ($1,$2,'customer.created','Old read no delivery','Body', now()-interval '199 days', now()-interval '200 days')
		RETURNING id::text`, tenantID, userID).Scan(&oldReadNoDelivery); err != nil {
		t.Fatal(err)
	}
	// 3) Old hidden email-only row with no delivery is safe to purge.
	var oldHiddenNoDelivery string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, delivered_in_app, created_at)
		VALUES ($1,$2,'customer.updated','Old hidden no delivery','Body', FALSE, now()-interval '200 days')
		RETURNING id::text`, tenantID, userID).Scan(&oldHiddenNoDelivery); err != nil {
		t.Fatal(err)
	}
	// 4) Old unread in-app notification must not be deleted prematurely.
	var oldUnread string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, created_at)
		VALUES ($1,$2,'inventory.low_stock','Old unread','Body', now()-interval '400 days')
		RETURNING id::text`, tenantID, userID).Scan(&oldUnread); err != nil {
		t.Fatal(err)
	}
	// 5) Recent read notification remains.
	var recentRead string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, read_at, created_at)
		VALUES ($1,$2,'customer.created','Recent read','Body', now()-interval '10 days', now()-interval '10 days')
		RETURNING id::text`, tenantID, userID).Scan(&recentRead); err != nil {
		t.Fatal(err)
	}

	// Audit retention policy remains 730 days: 100-day row kept, 800-day row deleted.
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO audit_logs (tenant_id, action, entity_type, created_at)
		VALUES ($1,'phase1.old.audit','test', now()-interval '800 days'),
		       ($1,'phase1.recent.audit','test', now()-interval '100 days')`, tenantID); err != nil {
		t.Fatal(err)
	}

	worker := scheduler.NewRetentionWorker(env.pool)
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("retention run: %v", err)
	}
	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := env.pool.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			t.Fatalf("count query: %v", err)
		}
		return n
	}
	if count(`SELECT count(*) FROM notifications WHERE id=$1`, keptNotification) != 1 ||
		count(`SELECT count(*) FROM notification_deliveries WHERE id=$1`, keptDelivery) != 1 ||
		count(`SELECT count(*) FROM notification_delivery_attempts WHERE delivery_id=$1`, keptDelivery) != 1 {
		t.Fatal("retention deleted notification/delivery/attempt history")
	}
	if count(`SELECT count(*) FROM notifications WHERE id=$1`, oldReadNoDelivery) != 0 ||
		count(`SELECT count(*) FROM notifications WHERE id=$1`, oldHiddenNoDelivery) != 0 {
		t.Fatal("safe-to-purge old notifications were not removed")
	}
	if count(`SELECT count(*) FROM notifications WHERE id=$1`, oldUnread) != 1 ||
		count(`SELECT count(*) FROM notifications WHERE id=$1`, recentRead) != 1 {
		t.Fatal("retention deleted unread or recent notification prematurely")
	}
	if count(`SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='phase1.old.audit'`, tenantID) != 0 ||
		count(`SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='phase1.recent.audit'`, tenantID) != 1 {
		t.Fatal("audit log retention boundary changed unexpectedly")
	}

	// Legal hold on notifications scope must pause notification deletion.
	var heldNotification string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, read_at, created_at)
		VALUES ($1,$2,'customer.created','Held old read','Body', now()-interval '199 days', now()-interval '200 days')
		RETURNING id::text`, tenantID, userID).Scan(&heldNotification); err != nil {
		t.Fatal(err)
	}
	var holdID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO legal_holds (tenant_id, name, scope, reason)
		VALUES ($1,'Phase1 notification hold','notifications','Preserve notification evidence') RETURNING id::text`,
		tenantID).Scan(&holdID); err != nil {
		t.Fatal(err)
	}
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("retention with hold: %v", err)
	}
	if count(`SELECT count(*) FROM notifications WHERE id=$1`, heldNotification) != 1 {
		t.Fatal("retention ignored active notifications legal hold")
	}
	if _, err := env.pool.Exec(ctx, `UPDATE legal_holds SET status='released', released_at=now() WHERE id=$1`, holdID); err != nil {
		t.Fatal(err)
	}
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("retention after hold release: %v", err)
	}
	if count(`SELECT count(*) FROM notifications WHERE id=$1`, heldNotification) != 0 {
		t.Fatal("held notification was not purged after legal hold release")
	}
}
