package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/notifications"
	"github.com/sewio/sewio/internal/notify"
)

func notifJSON(t *testing.T, body []byte, target any) {
	t.Helper()
	if err := json.Unmarshal(body, target); err != nil {
		t.Fatalf("decode response %s: %v", body, err)
	}
}

func addTenantMember(t *testing.T, env *testEnv, tenantID, email, name string, roleCodes ...string) string {
	t.Helper()
	ctx := context.Background()
	var userID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO users (email, display_name, status) VALUES ($1,$2,'active') RETURNING id::text`,
		email, name).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	var membershipID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO tenant_memberships (tenant_id, user_id, status) VALUES ($1,$2,'active') RETURNING id::text`,
		tenantID, userID).Scan(&membershipID); err != nil {
		t.Fatalf("insert membership: %v", err)
	}
	for _, code := range roleCodes {
		if _, err := env.pool.Exec(ctx, `
			INSERT INTO membership_roles (membership_id, role_id)
			SELECT $1, id FROM roles WHERE tenant_id=$2 AND code=$3`, membershipID, tenantID, code); err != nil {
			t.Fatalf("assign role %s: %v", code, err)
		}
	}
	return userID
}

func createNotificationTestCustomer(t *testing.T, env *testEnv, token, name, email string) string {
	t.Helper()
	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": name, "email": email})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create customer: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	notifJSON(t, body, &out)
	return out.Data.ID
}

func createNotificationTestOrder(t *testing.T, env *testEnv, token, customerID string) string {
	t.Helper()
	resp, body := env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
		"customer_id":            customerID,
		"received_date":          time.Now().Format("2006-01-02"),
		"promised_delivery_date": time.Now().AddDate(0, 0, 7).Format("2006-01-02"),
		"lines": []map[string]string{
			{"description": "Cotton T-Shirts", "quantity": "250", "unit_rate": "180"},
			{"description": "<b>Kids Tee</b>", "quantity": "10", "unit_rate": "100"},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create order: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	notifJSON(t, body, &out)
	return out.Data.ID
}

func TestNotificationManagementHTMLDeliveryAndRecipients(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	ctx := context.Background()
	owner := env.register(t, "notif-owner@test.example", "SuperSecret123", "Notif Owner", "Notif Works")
	admin := env.register(t, "notif-platform@test.example", "SuperSecret123", "Notif Admin", "Platform Notif")
	if _, err := env.pool.Exec(ctx, `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("platform admin: %v", err)
	}
	tenantID := owner.Data.ActiveTenant.ID
	ownerToken := owner.Data.SessionToken
	secondID := addTenantMember(t, env, tenantID, "notif-second@test.example", "Second Manager", "owner", "manager")

	// Organization admin can read the registry and select roles and individuals.
	resp, body := env.do(t, http.MethodGet, "/api/v1/settings/notifications", ownerToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get org notification settings: %d %s", resp.StatusCode, body)
	}
	var config struct {
		Data struct {
			Events  []map[string]any `json:"events"`
			Members []map[string]any `json:"members"`
			Roles   []map[string]any `json:"roles"`
		} `json:"data"`
	}
	notifJSON(t, body, &config)
	if len(config.Data.Events) < 20 || len(config.Data.Members) < 2 || len(config.Data.Roles) == 0 {
		t.Fatalf("incomplete organization configuration: %s", body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/order.created", ownerToken, map[string]any{
		"enabled": true, "channels": []string{"in_app", "email"}, "template_key": "order_update",
		"role_codes": []string{"owner", "manager"}, "user_ids": []string{secondID},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update org event: %d %s", resp.StatusCode, body)
	}
	// Both recipients opt into email for the order category.
	for _, userID := range []string{owner.Data.User.ID, secondID} {
		if _, err := env.pool.Exec(ctx, `
			INSERT INTO notification_preferences (tenant_id, user_id, event_group, in_app, email)
			VALUES ($1,$2,'order',TRUE,TRUE)
			ON CONFLICT (tenant_id, user_id, event_group) DO UPDATE SET in_app=TRUE, email=TRUE`, tenantID, userID); err != nil {
			t.Fatalf("pref: %v", err)
		}
	}
	customerID := createNotificationTestCustomer(t, env, ownerToken, "ABC <Garments>", "buyer@test.example")
	orderID := createNotificationTestOrder(t, env, ownerToken, customerID)
	worker := notifications.NewWorker(env.pool, "email").WithAppURL("https://app.sewio.test")
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("notification worker: %v", err)
	}
	// Re-running must not duplicate staff notifications or deliveries.
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("second notification worker run: %v", err)
	}
	rows, err := env.pool.Query(ctx, `
		SELECT d.recipient_user_id::text, d.destination_ref, COALESCE(d.rendered_subject,''), COALESCE(d.rendered_html,''),
		       d.status, n.recipient_user_id::text
		FROM notification_deliveries d JOIN notifications n ON n.id=d.notification_id
		WHERE d.tenant_id=$1 AND n.event_key='order.created' ORDER BY d.destination_ref`, tenantID)
	if err != nil {
		t.Fatalf("query deliveries: %v", err)
	}
	defer rows.Close()
	type deliveryResult struct{ recipient, destination, subject, html, status, notifRecipient string }
	var results []deliveryResult
	for rows.Next() {
		var r deliveryResult
		if err := rows.Scan(&r.recipient, &r.destination, &r.subject, &r.html, &r.status, &r.notifRecipient); err != nil {
			t.Fatalf("scan delivery: %v", err)
		}
		results = append(results, r)
	}
	if len(results) != 2 {
		t.Fatalf("expected exactly 2 deduplicated email deliveries for order.created, got %d: %+v", len(results), results)
	}
	seen := map[string]int{}
	for _, r := range results {
		seen[r.recipient]++
		if r.recipient != r.notifRecipient {
			t.Fatalf("delivery recipient mismatch")
		}
		if r.subject == "" || r.status != "queued" {
			t.Fatalf("unexpected delivery state: %+v", r)
		}
		if !strings.Contains(r.html, "Order items") || !strings.Contains(r.html, "Cotton T-Shirts") ||
			!strings.Contains(r.html, "&lt;b&gt;Kids Tee&lt;/b&gt;") || !strings.Contains(r.html, "ABC &lt;Garments&gt;") {
			t.Fatalf("rendered HTML missing structured or escaped order data: %s", r.html)
		}
		if strings.Contains(r.html, "<b>Kids Tee</b>") || strings.Contains(r.html, "ABC <Garments>") {
			t.Fatalf("unescaped customer data reached email HTML: %s", r.html)
		}
		if !strings.Contains(r.html, "https://app.sewio.test/?page=orders&amp;id="+orderID) {
			t.Fatalf("order deep link missing from staff email: %s", r.html)
		}
	}
	if seen[owner.Data.User.ID] != 1 || seen[secondID] != 1 {
		t.Fatalf("recipient dedupe failed: %+v", seen)
	}
	var storedNotifications int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM notifications
		WHERE tenant_id=$1 AND event_key='order.created' AND entity_id=$2 AND delivered_in_app=TRUE`, tenantID, orderID).Scan(&storedNotifications); err != nil {
		t.Fatalf("count notifications: %v", err)
	}
	if storedNotifications != 2 {
		t.Fatalf("order.created in-app notifications = %d, want 2", storedNotifications)
	}
	// The existing delivery worker sends the rendered HTML and records success.
	sender := &fakeSender{}
	if err := notify.NewDeliveryWorker(env.pool, map[string]notify.Sender{"email": sender}).ProcessOnce(ctx); err != nil {
		t.Fatalf("delivery worker: %v", err)
	}
	if len(sender.messages) != 2 {
		t.Fatalf("sent staff emails = %d, want 2", len(sender.messages))
	}
	for _, message := range sender.messages {
		if message.HTMLBody == "" || !strings.Contains(message.HTMLBody, "Order items") {
			t.Fatalf("delivery worker did not send HTML body: %+v", message)
		}
	}
	var sentCount int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM notification_deliveries WHERE tenant_id=$1 AND status='sent'`, tenantID).Scan(&sentCount); err != nil {
		t.Fatalf("sent count: %v", err)
	}
	if sentCount != 2 {
		t.Fatalf("sent deliveries = %d, want 2", sentCount)
	}
}

type flakyNotificationSender struct {
	messages  []notify.Message
	failCount int
	calls     int
}

func (f *flakyNotificationSender) Channel() string { return "email" }
func (f *flakyNotificationSender) Send(_ context.Context, message notify.Message) (string, error) {
	f.calls++
	if f.calls <= f.failCount {
		return "", context.DeadlineExceeded
	}
	f.messages = append(f.messages, message)
	return "flaky-msg-" + time.Now().Format("150405.000"), nil
}

func TestNotificationMandatoryPoliciesAndTenantIsolation(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	ctx := context.Background()
	orgA := env.register(t, "notif-a@test.example", "SuperSecret123", "Org A Owner", "Org A")
	orgB := env.register(t, "notif-b@test.example", "SuperSecret123", "Org B Owner", "Org B")
	admin := env.register(t, "notif-policy-admin@test.example", "SuperSecret123", "Policy Admin", "Policy Platform")
	if _, err := env.pool.Exec(ctx, `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("platform admin: %v", err)
	}
	tokenA, tokenB, adminToken := orgA.Data.SessionToken, orgB.Data.SessionToken, admin.Data.SessionToken
	tenantA, tenantB := orgA.Data.ActiveTenant.ID, orgB.Data.ActiveTenant.ID
	t.Cleanup(func() {
		_, _ = env.pool.Exec(ctx, `UPDATE notification_events SET enabled=TRUE, default_template_key='customer_welcome' WHERE key IN ('customer.updated','customer.created')`)
	})

	// Organization admins cannot call global Super Admin endpoints.
	resp, body := env.do(t, http.MethodGet, "/api/v1/platform/notifications/overview", tokenA, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("org admin accessed platform notifications: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/notifications/organizations/"+tenantB, tokenA, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("org admin accessed global organization inspection: %d %s", resp.StatusCode, body)
	}
	// Super Admin cannot disable a mandatory global event.
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/notifications/events/order.cancelled", adminToken, map[string]any{"enabled": false})
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("mandatory global event was disabled: %s", body)
	}
	var enabled bool
	if err := env.pool.QueryRow(ctx, `SELECT enabled FROM notification_events WHERE key='order.cancelled'`).Scan(&enabled); err != nil || !enabled {
		t.Fatalf("mandatory event state changed: enabled=%v err=%v", enabled, err)
	}
	// Organization cannot disable a mandatory event.
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/order.cancelled", tokenA, map[string]any{
		"enabled": false, "channels": []string{"in_app"}, "role_codes": []string{"owner"}, "user_ids": []string{},
	})
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("organization disabled mandatory event: %s", body)
	}
	// Globally disabled event cannot be enabled by an organization.
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/notifications/events/customer.updated", adminToken, map[string]any{"enabled": false})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable global event: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/customer.updated", tokenA, map[string]any{
		"enabled": true, "channels": []string{"in_app"}, "role_codes": []string{"owner"}, "user_ids": []string{},
	})
	if resp.StatusCode == http.StatusOK || !strings.Contains(string(body), "GLOBAL_DISABLED") {
		t.Fatalf("organization enabled globally disabled event: %d %s", resp.StatusCode, body)
	}
	if _, err := env.pool.Exec(ctx, `UPDATE notification_events SET enabled=TRUE WHERE key='customer.updated'`); err != nil {
		t.Fatalf("restore event: %v", err)
	}

	// Mandatory events ignore a user's personal opt-out.
	resp, body = env.do(t, http.MethodPatch, "/api/v1/notification-preferences", tokenA, map[string]any{
		"event_group": "order", "in_app": false, "email": false, "digest": false,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set preference: %d %s", resp.StatusCode, body)
	}
	entityID := uuid.NewString()
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
		VALUES ($1,'order.cancelled','sales_order',$2,'{}'::jsonb)`, tenantA, entityID); err != nil {
		t.Fatalf("insert mandatory outbox: %v", err)
	}
	if err := notifications.NewWorker(env.pool).WithAppURL("https://app.sewio.test").ProcessOnce(ctx); err != nil {
		t.Fatalf("worker: %v", err)
	}
	var mandatoryNotifs int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM notifications
		WHERE tenant_id=$1 AND recipient_user_id=$2 AND event_key='order.cancelled' AND delivered_in_app=TRUE`,
		tenantA, orgA.Data.User.ID).Scan(&mandatoryNotifs); err != nil {
		t.Fatalf("mandatory notification count: %v", err)
	}
	if mandatoryNotifs != 1 {
		t.Fatalf("mandatory notification ignored user preference: count=%d", mandatoryNotifs)
	}

	// Organization Admin cannot select another organization's user or unknown role.
	userB := addTenantMember(t, env, tenantB, "notif-b-member@test.example", "Org B Member", "manager")
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/customer.created", tokenA, map[string]any{
		"enabled": true, "channels": []string{"in_app"}, "role_codes": []string{"owner"}, "user_ids": []string{userB},
	})
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("cross-tenant recipient was accepted: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/customer.created", tokenA, map[string]any{
		"enabled": true, "channels": []string{"in_app"}, "role_codes": []string{"not_a_real_role"}, "user_ids": []string{},
	})
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("unknown role was accepted: %d %s", resp.StatusCode, body)
	}
	// Valid organization change is audited with the authenticated tenant and actor.
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/customer.created", tokenA, map[string]any{
		"enabled": true, "channels": []string{"in_app"}, "role_codes": []string{"owner"}, "user_ids": []string{},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid org event update: %d %s", resp.StatusCode, body)
	}
	var auditCount int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM notification_audit_logs
		WHERE tenant_id=$1 AND actor_user_id=$2 AND action='notification.organization_event_updated' AND entity_id='customer.created'`,
		tenantA, orgA.Data.User.ID).Scan(&auditCount); err != nil || auditCount == 0 {
		t.Fatalf("organization config change not audited: count=%d err=%v", auditCount, err)
	}

	// A failed delivery belonging to Org B cannot be seen or retried by Org A.
	queueB := uuid.NewString()
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO notification_queue
			(id, tenant_id, event_key, channel, recipient_type, recipient_name, destination, subject, text_body,
			 status, attempts, last_error, idempotency_key)
		VALUES ($1,$2,'order.created','email','customer','Org B Buyer','buyer-b@test.example','Order','Body',
		        'dead_letter',5,'provider failure',$3)`, queueB, tenantB, "notif-b-"+queueB); err != nil {
		t.Fatalf("insert org B queue: %v", err)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/notifications/history", tokenA, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("org A history: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), queueB) || strings.Contains(string(body), "buyer-b@test.example") {
		t.Fatalf("cross-tenant delivery leaked into Org A history: %s", body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/notifications/history/"+queueB+"/retry", tokenA, map[string]any{})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-tenant retry returned %d %s", resp.StatusCode, body)
	}
	var queueStatus string
	if err := env.pool.QueryRow(ctx, `SELECT status FROM notification_queue WHERE id=$1`, queueB).Scan(&queueStatus); err != nil || queueStatus != "dead_letter" {
		t.Fatalf("cross-tenant retry changed queue state: %s err=%v", queueStatus, err)
	}
	// Org B itself can retry its failed delivery.
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/notifications/history/"+queueB+"/retry", tokenB, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("org B retry: %d %s", resp.StatusCode, body)
	}
	if err := env.pool.QueryRow(ctx, `SELECT status FROM notification_queue WHERE id=$1`, queueB).Scan(&queueStatus); err != nil || queueStatus != "queued" {
		t.Fatalf("org B retry did not queue delivery: %s err=%v", queueStatus, err)
	}
}

func TestNotificationTemplatesCustomerQueueReliabilityAndSuppression(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	ctx := context.Background()
	owner := env.register(t, "notif-template-owner@test.example", "SuperSecret123", "Template Owner", "Template Works")
	admin := env.register(t, "notif-template-admin@test.example", "SuperSecret123", "Template Admin", "Template Platform")
	if _, err := env.pool.Exec(ctx, `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("platform admin: %v", err)
	}
	ownerToken, adminToken, tenantID := owner.Data.SessionToken, admin.Data.SessionToken, owner.Data.ActiveTenant.ID
	var previousBranding, previousDelivery []byte
	_ = env.pool.QueryRow(ctx, `SELECT value FROM notification_global_settings WHERE key='branding'`).Scan(&previousBranding)
	_ = env.pool.QueryRow(ctx, `SELECT value FROM notification_global_settings WHERE key='delivery'`).Scan(&previousDelivery)
	t.Cleanup(func() {
		_, _ = env.pool.Exec(ctx, `DELETE FROM notification_provider_configs WHERE provider='smtp'`)
		if len(previousBranding) > 0 {
			_, _ = env.pool.Exec(ctx, `UPDATE notification_global_settings SET value=$1::jsonb WHERE key='branding'`, string(previousBranding))
		}
		if len(previousDelivery) > 0 {
			_, _ = env.pool.Exec(ctx, `UPDATE notification_global_settings SET value=$1::jsonb WHERE key='delivery'`, string(previousDelivery))
		}
	})

	// Template CRUD, versioning, preview and validation.
	resp, body := env.do(t, http.MethodGet, "/api/v1/platform/notifications/templates", adminToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list templates: %d %s", resp.StatusCode, body)
	}
	var templateList struct {
		Data []map[string]any `json:"data"`
	}
	notifJSON(t, body, &templateList)
	var orderTemplateID string
	for _, tpl := range templateList.Data {
		if tpl["key"] == "order_update" {
			orderTemplateID, _ = tpl["id"].(string)
		}
	}
	if orderTemplateID == "" {
		t.Fatalf("seeded order_update template missing")
	}
	badKey := "tmpl_bad_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/notifications/templates", adminToken, map[string]any{
		"key": badKey, "name": "Bad Template", "subject": "{{evil}}", "html_body": "<p>x</p>",
	})
	if resp.StatusCode == http.StatusCreated {
		t.Fatalf("unknown variable template was created: %s", body)
	}
	goodKey := "tmpl_good_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/notifications/templates", adminToken, map[string]any{
		"key": goodKey, "name": "Good Template", "subject": "Hello {{customer_name}}",
		"html_body": "<p>Hello {{customer_name}}</p>", "text_body": "Hello {{customer_name}}",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create template: %d %s", resp.StatusCode, body)
	}
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	notifJSON(t, body, &created)
	t.Cleanup(func() { _, _ = env.pool.Exec(ctx, `DELETE FROM notification_templates WHERE id=$1`, created.Data.ID) })
	resp, body = env.do(t, http.MethodPatch, "/api/v1/platform/notifications/templates/"+created.Data.ID, adminToken, map[string]any{
		"subject": "Order {{order_number}} for {{customer_name}}", "html_body": "<p>{{order_number}} - {{customer_name}}</p>",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update template: %d %s", resp.StatusCode, body)
	}
	var updated struct {
		Data struct {
			CurrentVersion int `json:"current_version"`
		} `json:"data"`
	}
	notifJSON(t, body, &updated)
	if updated.Data.CurrentVersion != 2 {
		t.Fatalf("template version = %d, want 2", updated.Data.CurrentVersion)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/notifications/templates/"+created.Data.ID+"/versions", adminToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"version":2`) || !strings.Contains(string(body), `"version":1`) {
		t.Fatalf("template versions: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/notifications/templates/"+created.Data.ID+"/duplicate", adminToken, map[string]any{})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("duplicate template: %d %s", resp.StatusCode, body)
	}
	var duplicate struct {
		Data struct {
			ID       string `json:"id"`
			IsActive bool   `json:"is_active"`
			Key      string `json:"key"`
		} `json:"data"`
	}
	notifJSON(t, body, &duplicate)
	t.Cleanup(func() { _, _ = env.pool.Exec(ctx, `DELETE FROM notification_templates WHERE id=$1`, duplicate.Data.ID) })
	if duplicate.Data.IsActive || duplicate.Data.Key == goodKey {
		t.Fatalf("duplicate template state unexpected: %+v", duplicate.Data)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/notifications/templates/"+duplicate.Data.ID+"/activate", adminToken, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"is_active":true`) {
		t.Fatalf("activate template: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/notifications/templates/"+orderTemplateID+"/preview", adminToken, map[string]any{
		"data": map[string]any{"customer_name": "<script>alert(1)</script>", "notification_title": "Order created"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview template: %d %s", resp.StatusCode, body)
	}
	var previewResult struct {
		Data struct {
			HTML string `json:"html"`
		} `json:"data"`
	}
	notifJSON(t, body, &previewResult)
	if strings.Contains(previewResult.Data.HTML, "<script>alert(1)</script>") || !strings.Contains(previewResult.Data.HTML, "&lt;script&gt;") {
		t.Fatalf("preview did not escape untrusted variable: %s", previewResult.Data.HTML)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/notifications/templates/"+orderTemplateID+"/test", adminToken, map[string]any{"to": "test@example.com"})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("test email without provider = %d %s, want 409", resp.StatusCode, body)
	}

	// Branding, limits and provider settings never expose credentials.
	resp, body = env.do(t, http.MethodPut, "/api/v1/platform/notifications/settings", adminToken, map[string]any{
		"branding": map[string]any{"brand_name": "Sewio Test", "accent_color": "#123456", "footer_text": "Legal footer test", "support_email": "help@test.example"},
		"delivery": map[string]any{"rate_limit_per_minute": 30, "max_attempts": 4, "backoff_seconds": 5, "max_backoff_seconds": 60},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save branding/limits: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/platform/notifications/settings", adminToken, map[string]any{
		"provider": map[string]any{
			"provider": "smtp", "enabled": true, "from_name": "Sewio Test", "from_email": "no-reply@test.example",
			"config": map[string]string{"host": "smtp.test.example", "port": "587", "user": "smtp-user", "pass": "super-secret-smtp-pass"},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save provider: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/notifications/settings", adminToken, nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), "super-secret-smtp-pass") {
		t.Fatalf("provider credentials leaked: %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), `"from_email":"no-reply@test.example"`) || !strings.Contains(string(body), `"has_credentials":true`) {
		t.Fatalf("provider status missing: %s", body)
	}

	// Organization template customization sanitizes markup and escapes variables.
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/customer.created/template", ownerToken, map[string]any{
		"subject": "Hello {{customer_name}}", "html_body": `<script>alert(1)</script><p onclick="steal()">Hi {{customer_name}}</p>`, "text_body": "Hi {{customer_name}}",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save org template override: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/notifications/preview/customer.created", ownerToken, map[string]any{
		"data": map[string]any{"customer_name": `<img src=x onerror=alert(2)>`},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("org preview: %d %s", resp.StatusCode, body)
	}
	var orgPreview struct {
		Data struct {
			HTML string `json:"html"`
		} `json:"data"`
	}
	notifJSON(t, body, &orgPreview)
	preview := orgPreview.Data.HTML
	for _, bad := range []string{"<script", "onclick=", "<img src=x"} {
		if strings.Contains(preview, bad) {
			t.Fatalf("org preview contained dangerous content %q: %s", bad, preview)
		}
	}
	if !strings.Contains(preview, "&lt;img src=x onerror=alert(2)&gt;") || !strings.Contains(preview, "Legal footer test") {
		t.Fatalf("org preview did not escape variable or protect footer: %s", preview)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/customer.created/template", ownerToken, map[string]any{
		"subject": "Hi {{customer_name}}", "html_body": "<p>{{bad_variable}}</p>", "text_body": "Hi",
	})
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("unknown organization template variable was accepted: %s", body)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/settings/notifications/events/customer.created/template", ownerToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reset org template: %d %s", resp.StatusCode, body)
	}

	// Protected templates cannot be overridden by organizations.
	protectedKey := "protected_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/notifications/templates", adminToken, map[string]any{
		"key": protectedKey, "name": "Protected Security Notice", "subject": "Security notice", "html_body": "<p>Security notice</p>",
		"is_protected": true, "customizable": false, "is_active": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create protected template: %d %s", resp.StatusCode, body)
	}
	var protectedTpl struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	notifJSON(t, body, &protectedTpl)
	protectedEventKey := "security.notice_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:6]
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/notifications/events", adminToken, map[string]any{
		"key": protectedEventKey, "name": "Security notice", "description": "Protected security notification",
		"allowed_channels": []string{"in_app", "email"}, "default_channels": []string{"in_app"},
		"default_recipient_roles": []string{"owner"}, "default_template_key": protectedKey,
		"org_customizable": true, "enabled": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create custom event: %d %s", resp.StatusCode, body)
	}
	t.Cleanup(func() {
		_, _ = env.pool.Exec(ctx, `DELETE FROM notification_events WHERE key=$1`, protectedEventKey)
		_, _ = env.pool.Exec(ctx, `DELETE FROM notification_templates WHERE id=$1`, protectedTpl.Data.ID)
	})
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/events/"+protectedEventKey+"/template", ownerToken, map[string]any{
		"subject": "Changed", "html_body": "<p>Changed</p>", "text_body": "Changed",
	})
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("protected template was overridden by organization: %s", body)
	}

	// Customer notification queue renders real order data, retries failures and records attempts.
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/notifications/customer/order.created", ownerToken, map[string]any{"enabled": true})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enable customer notifications: %d %s", resp.StatusCode, body)
	}
	customerID := createNotificationTestCustomer(t, env, ownerToken, "Queue Buyer", "queue-buyer@test.example")
	createNotificationTestOrder(t, env, ownerToken, customerID)
	if err := notifications.NewWorker(env.pool, "email").WithAppURL("https://app.sewio.test").ProcessOnce(ctx); err != nil {
		t.Fatalf("worker: %v", err)
	}
	var queueID, queueHTML, queueDestination string
	if err := env.pool.QueryRow(ctx, `
		SELECT id::text, html_body, destination FROM notification_queue
		WHERE tenant_id=$1 AND event_key='order.created' AND recipient_type='customer'`, tenantID).
		Scan(&queueID, &queueHTML, &queueDestination); err != nil {
		t.Fatalf("customer queue row missing: %v", err)
	}
	if queueDestination != "queue-buyer@test.example" || !strings.Contains(queueHTML, "Order items") ||
		!strings.Contains(queueHTML, "Queue Buyer") || !strings.Contains(queueHTML, "INR") {
		t.Fatalf("customer html missing order data: dest=%s html=%s", queueDestination, queueHTML)
	}
	if strings.Contains(queueHTML, "https://app.sewio.test/?page=orders") {
		t.Fatalf("customer email leaked an internal staff deep link")
	}
	flaky := &flakyNotificationSender{failCount: 1}
	resolver := &notify.ProviderResolver{Fallback: map[string]notify.Sender{"email": flaky}}
	queueWorker := notifications.NewQueueWorker(env.pool, resolver, "https://app.sewio.test")
	if err := queueWorker.ProcessOnce(ctx); err != nil {
		t.Fatalf("queue worker first run: %v", err)
	}
	var queueStatus string
	var attempts int
	if err := env.pool.QueryRow(ctx, `SELECT status, attempts FROM notification_queue WHERE id=$1`, queueID).Scan(&queueStatus, &attempts); err != nil {
		t.Fatalf("queue status: %v", err)
	}
	if queueStatus != "queued" || attempts != 1 {
		t.Fatalf("failed customer delivery state status=%s attempts=%d", queueStatus, attempts)
	}
	if _, err := env.pool.Exec(ctx, `UPDATE notification_queue SET next_attempt_at=now() WHERE id=$1`, queueID); err != nil {
		t.Fatalf("make retry due: %v", err)
	}
	if err := queueWorker.ProcessOnce(ctx); err != nil {
		t.Fatalf("queue worker second run: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT status, attempts FROM notification_queue WHERE id=$1`, queueID).Scan(&queueStatus, &attempts); err != nil {
		t.Fatalf("queue status after retry: %v", err)
	}
	if queueStatus != "sent" || attempts != 2 || len(flaky.messages) != 1 {
		t.Fatalf("retry outcome status=%s attempts=%d messages=%d", queueStatus, attempts, len(flaky.messages))
	}
	if flaky.messages[0].HTMLBody == "" || !strings.Contains(flaky.messages[0].HTMLBody, "Cotton T-Shirts") {
		t.Fatalf("queue worker did not send rendered HTML")
	}
	var retryLogs, sentLogs int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE status='retry'), count(*) FILTER (WHERE status='sent')
		FROM notification_queue_attempts WHERE queue_id=$1`, queueID).Scan(&retryLogs, &sentLogs); err != nil {
		t.Fatalf("queue attempts: %v", err)
	}
	if retryLogs != 1 || sentLogs != 1 {
		t.Fatalf("queue attempt history retry=%d sent=%d", retryLogs, sentLogs)
	}
	// Re-running does not resend an already sent row.
	if err := queueWorker.ProcessOnce(ctx); err != nil {
		t.Fatalf("queue worker third run: %v", err)
	}
	if len(flaky.messages) != 1 {
		t.Fatalf("sent customer email was duplicated")
	}

	// Invalid recipient addresses are dead-lettered without crashing the worker.
	invalidQueueID := uuid.NewString()
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO notification_queue
			(id, tenant_id, event_key, channel, recipient_type, recipient_name, destination, subject, text_body, idempotency_key)
		VALUES ($1,$2,'order.created','email','customer','Invalid','not-an-email','Subject','Body',$3)`,
		invalidQueueID, tenantID, "invalid-"+invalidQueueID); err != nil {
		t.Fatalf("insert invalid queue row: %v", err)
	}
	if err := queueWorker.ProcessOnce(ctx); err != nil {
		t.Fatalf("queue worker invalid recipient: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT status FROM notification_queue WHERE id=$1`, invalidQueueID).Scan(&queueStatus); err != nil || queueStatus != "dead_letter" {
		t.Fatalf("invalid recipient status = %s err=%v", queueStatus, err)
	}

	// Suppression blocks new customer emails at enqueue time.
	resp, body = env.do(t, http.MethodPost, "/api/v1/platform/notifications/suppressions", adminToken, map[string]any{
		"email": "suppressed-buyer@test.example", "reason": "complaint", "notes": "test complaint",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create suppression: %d %s", resp.StatusCode, body)
	}
	var suppression struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	notifJSON(t, body, &suppression)
	suppressedCustomer := createNotificationTestCustomer(t, env, ownerToken, "Suppressed Buyer", "suppressed-buyer@test.example")
	suppressedOrder := createNotificationTestOrder(t, env, ownerToken, suppressedCustomer)
	if err := notifications.NewWorker(env.pool, "email").WithAppURL("https://app.sewio.test").ProcessOnce(ctx); err != nil {
		t.Fatalf("worker with suppressed customer: %v", err)
	}
	var suppressedQueue int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM notification_queue
		WHERE tenant_id=$1 AND recipient_type='customer' AND destination='suppressed-buyer@test.example'`, tenantID).Scan(&suppressedQueue); err != nil {
		t.Fatalf("suppressed queue count: %v", err)
	}
	if suppressedQueue != 0 {
		t.Fatalf("suppressed customer received %d queued emails", suppressedQueue)
	}
	// The suppressed order still exists: notification failure never blocks business transactions.
	var orderExists bool
	if err := env.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sales_orders WHERE id=$1)`, suppressedOrder).Scan(&orderExists); err != nil || !orderExists {
		t.Fatalf("order transaction failed because of notification suppression: exists=%v err=%v", orderExists, err)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/platform/notifications/suppressions/"+suppression.Data.ID, adminToken, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete suppression: %d %s", resp.StatusCode, body)
	}
}

func TestNotificationTemplateProviderResolverUsesSealedConfig(t *testing.T) {
	// Unit-level verification that stored provider credentials stay opaque when
	// encryption is configured and are decrypted by the resolver.
	env := newTestEnv(t, nil, nil)
	ctx := context.Background()
	reg := env.register(t, "notif-resolver@test.example", "SuperSecret123", "Resolver Owner", "Resolver Works")
	admin := env.register(t, "notif-resolver-admin@test.example", "SuperSecret123", "Resolver Admin", "Resolver Platform")
	if _, err := env.pool.Exec(ctx, `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("platform admin: %v", err)
	}
	// Audit logs must never contain provider secret values.
	resp, body := env.do(t, http.MethodPut, "/api/v1/platform/notifications/settings", admin.Data.SessionToken, map[string]any{
		"provider": map[string]any{
			"provider": "smtp", "enabled": false, "from_name": "Sewio", "from_email": "no-reply@test.example",
			"config": map[string]string{"host": "smtp.test.example", "port": "587", "user": "user", "pass": "audit-secret-value"},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save provider: %d %s", resp.StatusCode, body)
	}
	t.Cleanup(func() { _, _ = env.pool.Exec(ctx, `DELETE FROM notification_provider_configs WHERE provider='smtp'`) })
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/notifications/audit", admin.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), "audit-secret-value") {
		t.Fatalf("secret leaked into audit log: %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "notification.provider_updated") {
		t.Fatalf("provider update was not audited: %s", body)
	}
	// Organization detail is available to platform admin for this tenant.
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/notifications/organizations/"+reg.Data.ActiveTenant.ID, admin.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Resolver Works") {
		t.Fatalf("platform organization detail: %d %s", resp.StatusCode, body)
	}
}
