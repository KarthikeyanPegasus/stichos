package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/notifications"
	"github.com/sewio/sewio/internal/notify"
)

var notificationChannels = []string{"in_app", "email", "sms", "whatsapp"}

func notificationsLoadEvent(r *http.Request, a *API, key string) (notifications.EventDef, error) {
	return notifications.LoadEvent(r.Context(), a.pool, key)
}

func (a *API) recordNotificationAudit(r *http.Request, p identity.Principal, action, entityType, entityID string, before, after any) {
	a.recordNotificationAuditWithTenant(r.Context(), p, nil, action, entityType, entityID, before, after)
}

func (a *API) recordTenantNotificationAudit(r *http.Request, p identity.Principal, action, entityType, entityID string, before, after any) {
	if p.ActiveTenant == nil {
		return
	}
	tenantID := p.ActiveTenant.ID
	a.recordNotificationAuditWithTenant(r.Context(), p, &tenantID, action, entityType, entityID, before, after)
}

func (a *API) recordNotificationAuditWithTenant(ctx context.Context, p identity.Principal, tenantID *string, action, entityType, entityID string, before, after any) {
	var beforeRaw, afterRaw []byte
	if before != nil {
		beforeRaw, _ = json.Marshal(before)
	}
	if after != nil {
		afterRaw, _ = json.Marshal(after)
	}
	actor := p.User.ID
	_, err := a.pool.Exec(ctx, `
		INSERT INTO notification_audit_logs
			(tenant_id, actor_user_id, action, entity_type, entity_id, before, after)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		tenantID, actor, action, entityType, entityID, nullableJSON(beforeRaw), nullableJSON(afterRaw))
	if err != nil {
		slog.Error("record notification audit", "action", action, "error", err)
	}
}

func nullableJSON(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return raw
}

func (a *API) notificationBranding(ctx context.Context, tenantID string) notifications.Branding {
	branding := notifications.LoadGlobalBranding(ctx, a.pool)
	if tenantID != "" {
		var name, logo string
		if err := a.pool.QueryRow(ctx, `
			SELECT display_name, COALESCE(settings->>'logo_url', settings #>> '{branding,logo_url}', '')
			FROM tenants WHERE id=$1`, tenantID).Scan(&name, &logo); err == nil {
			branding.OrganizationName = name
			branding.OrganizationLogo = logo
		}
	}
	return branding
}

func (a *API) notificationStaticSenders() map[string]notify.Sender {
	senders := map[string]notify.Sender{}
	switch {
	case a.cfg.MailjetEnabled():
		mailjet := notify.NewMailjet(a.cfg.MailjetAPIKey, a.cfg.MailjetAPISecret,
			a.cfg.MailjetFromEmail, a.cfg.MailjetFromName, a.cfg.MailjetSandbox)
		if a.cfg.MailjetEndpoint != "" {
			mailjet.Endpoint = a.cfg.MailjetEndpoint
		}
		senders["email"] = mailjet
	case a.cfg.SMTPHost != "" && a.cfg.SMTPFrom != "":
		senders["email"] = &notify.EmailSMTP{Host: a.cfg.SMTPHost, Port: a.cfg.SMTPPort,
			User: a.cfg.SMTPUser, Pass: a.cfg.SMTPPass, From: a.cfg.SMTPFrom}
	}
	if a.cfg.SMSWebhookURL != "" {
		senders["sms"] = notify.NewWebhook("sms", a.cfg.SMSWebhookURL, a.cfg.SMSToken)
	}
	if a.cfg.WhatsAppWebhookURL != "" {
		senders["whatsapp"] = notify.NewWebhook("whatsapp", a.cfg.WhatsAppWebhookURL, a.cfg.WhatsAppToken)
	}
	return senders
}

func notificationsMessage(to, subject, textBody, htmlBody string) notify.Message {
	return notify.Message{To: to, Subject: subject, Body: textBody, HTMLBody: htmlBody, Reference: "notification-test-" + strconv.FormatInt(time.Now().UnixNano(), 36)}
}

func (a *API) notificationProviderResolver() *notify.ProviderResolver {
	return &notify.ProviderResolver{Pool: a.pool, Sealer: a.sealer, Fallback: a.notificationStaticSenders()}
}

func (a *API) notificationTemplateByID(ctx context.Context, id string) (notifications.Template, error) {
	var tpl notifications.Template
	err := a.pool.QueryRow(ctx, `
		SELECT key, name, subject, html_body, text_body, is_active, is_protected, customizable, current_version
		FROM notification_templates WHERE id=$1`, id).
		Scan(&tpl.Key, &tpl.Name, &tpl.Subject, &tpl.HTMLBody, &tpl.TextBody, &tpl.IsActive,
			&tpl.IsProtected, &tpl.Customizable, &tpl.CurrentVersion)
	return tpl, err
}

func validNotificationTemplateKey(key string) bool {
	if key == "" || len(key) > 100 {
		return false
	}
	for _, ch := range key {
		if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '_' && ch != '-' {
			return false
		}
	}
	return true
}

func validNotificationEventKey(key string) bool {
	if key == "" || len(key) > 120 || !strings.Contains(key, ".") {
		return false
	}
	for _, ch := range key {
		if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '_' && ch != '.' {
			return false
		}
	}
	return true
}

func validChannelList(channels []string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, channel := range channels {
		channel = strings.TrimSpace(channel)
		if channel == "" || seen[channel] {
			continue
		}
		valid := false
		for _, allowed := range notificationChannels {
			if channel == allowed {
				valid = true
				break
			}
		}
		if !valid {
			return nil, fmt.Errorf("unsupported channel %q", channel)
		}
		seen[channel] = true
		out = append(out, channel)
	}
	return out, nil
}

func notificationContainsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func cleanTemplateVariables(raw map[string]any) map[string]any {
	subject, _ := raw["subject"].(string)
	htmlBody, _ := raw["html_body"].(string)
	textBody, _ := raw["text_body"].(string)
	raw["variables"] = notifications.TemplateVariables(subject + "\n" + htmlBody + "\n" + textBody)
	return raw
}

func (a *API) listNotificationDeliveries(ctx context.Context, tenantID, status, channel, eventKey string, limit int) ([]map[string]any, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	rows, err := a.pool.Query(ctx, `
		SELECT * FROM (
			SELECT d.id::text AS id, d.tenant_id::text AS tenant_id, t.display_name AS tenant_name,
			       COALESCE(n.event_key,'') AS event_key, 'staff'::text AS recipient_type,
			       d.recipient_user_id::text AS recipient_ref, u.display_name AS recipient_name,
			       d.destination_ref AS destination, d.channel, d.status, d.attempts,
			       COALESCE(d.provider,'') AS provider, COALESCE(d.provider_message_id,'') AS provider_message_id,
			       d.error_code, d.error_detail_redacted AS error_detail,
			       d.created_at, d.sent_at, 'delivery'::text AS source
			FROM notification_deliveries d
			JOIN tenants t ON t.id=d.tenant_id
			JOIN notifications n ON n.id=d.notification_id AND n.tenant_id=d.tenant_id
			JOIN users u ON u.id=d.recipient_user_id
			UNION ALL
			SELECT q.id::text AS id, q.tenant_id::text AS tenant_id, t.display_name AS tenant_name,
			       q.event_key, q.recipient_type, q.recipient_ref::text AS recipient_ref, q.recipient_name,
			       q.destination, q.channel, q.status, q.attempts,
			       COALESCE(q.provider,'') AS provider, COALESCE(q.provider_message_id,'') AS provider_message_id,
			       CASE WHEN q.status='dead_letter' THEN 'dead_letter'
			            WHEN q.last_error IS NOT NULL THEN 'delivery_failed' ELSE NULL END AS error_code,
			       q.last_error AS error_detail, q.created_at, q.sent_at, 'queue'::text AS source
			FROM notification_queue q
			JOIN tenants t ON t.id=q.tenant_id
		) combined
		WHERE ($1='' OR tenant_id=$1)
		  AND ($2='' OR status=$2)
		  AND ($3='' OR channel=$3)
		  AND ($4='' OR event_key=$4)
		ORDER BY created_at DESC LIMIT $5`, tenantID, status, channel, eventKey, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	fields := rows.FieldDescriptions()
	out := []map[string]any{}
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return nil, err
		}
		row := make(map[string]any, len(fields))
		for i, field := range fields {
			row[field.Name] = values[i]
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (a *API) retryNotificationDelivery(ctx context.Context, id, tenantID string) (string, bool, error) {
	if tenantID != "" {
		tag, err := a.pool.Exec(ctx, `
			UPDATE notification_queue
			SET status='queued', attempts=0, next_attempt_at=now(), last_error=NULL, locked_at=NULL, updated_at=now()
			WHERE id=$1 AND tenant_id=$2 AND status IN ('dead_letter','failed','queued','cancelled')`, id, tenantID)
		if err != nil {
			return "", false, err
		}
		if tag.RowsAffected() > 0 {
			return "queue", true, nil
		}
		tag, err = a.pool.Exec(ctx, `
			UPDATE notification_deliveries
			SET status='queued', next_attempt_at=now(), attempts=0, error_code=NULL, updated_at=now()
			WHERE id=$1 AND tenant_id=$2 AND status IN ('failed','queued')`, id, tenantID)
		if err != nil {
			return "", false, err
		}
		if tag.RowsAffected() > 0 {
			return "delivery", true, nil
		}
		return "", false, nil
	}
	tag, err := a.pool.Exec(ctx, `
		UPDATE notification_queue
		SET status='queued', attempts=0, next_attempt_at=now(), last_error=NULL, locked_at=NULL, updated_at=now()
		WHERE id=$1 AND status IN ('dead_letter','failed','queued','cancelled')`, id)
	if err != nil {
		return "", false, err
	}
	if tag.RowsAffected() > 0 {
		return "queue", true, nil
	}
	tag, err = a.pool.Exec(ctx, `
		UPDATE notification_deliveries
		SET status='queued', next_attempt_at=now(), attempts=0, error_code=NULL, updated_at=now()
		WHERE id=$1 AND status IN ('failed','queued')`, id)
	if err != nil {
		return "", false, err
	}
	if tag.RowsAffected() > 0 {
		return "delivery", true, nil
	}
	return "", false, nil
}

func notificationLimit(r *http.Request, fallback, max int) int {
	value, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if value < 1 || value > max {
		return fallback
	}
	return value
}

func (a *API) listNotificationAudit(ctx context.Context, tenantID string, limit int) ([]map[string]any, error) {
	if limit < 1 || limit > 300 {
		limit = 150
	}
	return queryMaps(ctx, a.pool, `
		SELECT l.id::text AS id, l.tenant_id::text AS tenant_id, t.display_name AS tenant_name,
		       l.actor_user_id::text AS actor_user_id, COALESCE(u.display_name,'System') AS actor_name,
		       COALESCE(u.email::text,'') AS actor_email, l.action, l.entity_type, l.entity_id,
		       l.before, l.after, l.created_at
		FROM notification_audit_logs l
		LEFT JOIN tenants t ON t.id=l.tenant_id
		LEFT JOIN users u ON u.id=l.actor_user_id
		WHERE ($1='' OR l.tenant_id::text=$1)
		ORDER BY l.created_at DESC LIMIT $2`, tenantID, limit)
}
