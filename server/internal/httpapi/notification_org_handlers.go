package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/notifications"
)

func (a *API) handleGetOrganizationNotificationSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.notifications") {
		return
	}
	ctx := r.Context()
	tenantID := p.ActiveTenant.ID
	eventRows, err := queryMaps(ctx, a.pool, `
		SELECT key, name, description, module, category, allowed_channels, default_channels,
		       default_recipient_roles, default_template_key, enabled, mandatory, org_customizable,
		       customer_supported, default_customer_enabled, priority, sort_order
		FROM notification_events ORDER BY sort_order, key`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	orgRows, _ := queryMaps(ctx, a.pool, `
		SELECT event_key, enabled, channels, template_key, recipients_customized, updated_at
		FROM organization_notification_settings WHERE tenant_id=$1`, tenantID)
	orgMap := map[string]map[string]any{}
	for _, row := range orgRows {
		if key, ok := row["event_key"].(string); ok {
			orgMap[key] = row
		}
	}
	events := make([]map[string]any, 0, len(eventRows))
	for _, row := range eventRows {
		key, _ := row["key"].(string)
		res, err := notifications.Resolve(ctx, a.pool, tenantID, key)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		item := map[string]any{
			"key": key, "name": row["name"], "description": row["description"], "module": row["module"],
			"category": row["category"], "allowed_channels": row["allowed_channels"],
			"default_channels": row["default_channels"], "default_recipient_roles": row["default_recipient_roles"],
			"default_template_key": row["default_template_key"], "enabled": row["enabled"],
			"mandatory": row["mandatory"], "org_customizable": row["org_customizable"],
			"customer_supported": row["customer_supported"], "default_customer_enabled": row["default_customer_enabled"],
			"priority":          row["priority"],
			"effective_enabled": res.Enabled, "effective_channels": res.Channels,
			"effective_roles": res.Roles, "effective_users": res.Users,
			"effective_customer_enabled": res.CustomerEnabled, "effective_template_key": res.TemplateKey,
			"recipients_customized": res.RecipientsSet,
		}
		if org, ok := orgMap[key]; ok {
			item["org_enabled"] = org["enabled"]
			item["org_channels"] = org["channels"]
			item["org_template_key"] = org["template_key"]
			item["org_recipients_customized"] = org["recipients_customized"]
			item["org_updated_at"] = org["updated_at"]
		}
		events = append(events, item)
	}
	roles, _ := queryMaps(ctx, a.pool, `
		SELECT id::text AS id, code, name, description, is_system FROM roles WHERE tenant_id=$1
		ORDER BY is_system DESC, name`, tenantID)
	members, _ := queryMaps(ctx, a.pool, `
		SELECT u.id::text AS id, u.display_name, u.email::text AS email,
		       COALESCE(string_agg(DISTINCT r.code, ',' ORDER BY r.code), '') AS role_codes
		FROM tenant_memberships tm
		JOIN users u ON u.id=tm.user_id
		LEFT JOIN membership_roles mr ON mr.membership_id=tm.id
		LEFT JOIN roles r ON r.id=mr.role_id
		WHERE tm.tenant_id=$1 AND tm.status='active' AND u.status='active'
		GROUP BY u.id, u.display_name, u.email ORDER BY u.display_name`, tenantID)
	for _, member := range members {
		if raw, ok := member["role_codes"].(string); ok {
			if raw == "" {
				member["role_codes"] = []string{}
			} else {
				member["role_codes"] = strings.Split(raw, ",")
			}
		}
	}
	templates, _ := queryMaps(ctx, a.pool, `
		SELECT id::text AS id, key, name, category, subject, html_body, text_body, is_protected, customizable
		FROM notification_templates WHERE is_active=TRUE ORDER BY category, name`)
	for _, tpl := range templates {
		cleanTemplateVariables(tpl)
	}
	orgTemplates, _ := queryMaps(ctx, a.pool, `
		SELECT event_key, subject, html_body, text_body, updated_at
		FROM organization_notification_templates WHERE tenant_id=$1`, tenantID)
	templateChanges, _ := queryMaps(ctx, a.pool, `
		SELECT c.id::text AS id, c.event_key, c.action, c.subject, c.html_body, c.text_body, c.status,
		       c.requested_by::text AS requested_by, c.requested_at, c.reviewed_by::text AS reviewed_by,
		       c.reviewed_at, COALESCE(c.review_note, '') AS review_note, c.applied_at
		FROM organization_notification_template_changes c
		WHERE c.tenant_id=$1 ORDER BY c.requested_at DESC LIMIT 100`, tenantID)
	templateEditingAllowed, planCode, err := a.notificationTemplateEditingAllowed(ctx, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	branding := a.notificationBranding(ctx, tenantID)
	writeData(w, http.StatusOK, map[string]any{
		"events": events, "roles": roles, "members": members, "templates": templates,
		"organization_templates": orgTemplates, "template_changes": templateChanges,
		"template_editing_allowed":   templateEditingAllowed,
		"template_editing_plan_code": planCode,
		"template_editing_feature":   notificationTemplateCustomizationFeature,
		"branding":                   branding,
	}, nil)
}

func (a *API) handleUpdateOrganizationNotificationEvent(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.notifications") {
		return
	}
	key := r.PathValue("key")
	def, err := notifications.LoadEvent(r.Context(), a.pool, key)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !def.Registered {
		a.fail(w, r, errNotFound)
		return
	}
	if !def.Enabled {
		a.fail(w, r, invalid("event_key", "GLOBAL_DISABLED", "This notification event is disabled globally by Super Admin."))
		return
	}
	if !def.OrgCustomizable {
		a.fail(w, r, invalid("event_key", "LOCKED", "This notification policy is controlled by Super Admin."))
		return
	}
	var in struct {
		Enabled     *bool     `json:"enabled"`
		Channels    *[]string `json:"channels"`
		TemplateKey *string   `json:"template_key"`
		RoleCodes   *[]string `json:"role_codes"`
		UserIDs     *[]string `json:"user_ids"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	ctx := r.Context()

	var finalChannels []string
	if in.Channels != nil {
		channels, err := validChannelList(*in.Channels)
		if err != nil {
			a.fail(w, r, invalid("channels", "INVALID", "One or more selected channels are not supported."))
			return
		}
		for _, channel := range channels {
			if !notificationContainsString(def.AllowedChannels, channel) {
				a.fail(w, r, invalid("channels", "INVALID", "A selected channel is not available for this event."))
				return
			}
		}
		finalChannels = channels
	}
	var finalTemplate *string
	if in.TemplateKey != nil {
		value := strings.TrimSpace(*in.TemplateKey)
		if value != "" {
			tpl, err := a.notificationTemplateByIDOrKey(ctx, value)
			if err != nil || !tpl.IsActive {
				a.fail(w, r, invalid("template_key", "NOT_FOUND", "Select an active email template."))
				return
			}
			value = tpl.Key
		}
		if value == "" {
			finalTemplate = nil
		} else {
			finalTemplate = &value
		}
	}
	var roleCodes []string
	if in.RoleCodes != nil {
		roleCodes = sanitizeRoleCodes(*in.RoleCodes)
		if len(roleCodes) > 0 {
			var count int
			if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM roles WHERE tenant_id=$1 AND code = ANY($2::text[])`, tenantID, roleCodes).Scan(&count); err != nil {
				a.fail(w, r, err)
				return
			}
			if count != len(roleCodes) {
				a.fail(w, r, invalid("role_codes", "INVALID", "One or more selected roles do not belong to this organization."))
				return
			}
		}
	}
	var userIDs []string
	if in.UserIDs != nil {
		seen := map[string]bool{}
		for _, raw := range *in.UserIDs {
			value := strings.TrimSpace(raw)
			if value == "" || seen[value] {
				continue
			}
			if _, err := uuid.Parse(value); err != nil {
				a.fail(w, r, invalid("user_ids", "INVALID", "One or more selected users are invalid."))
				return
			}
			seen[value] = true
			userIDs = append(userIDs, value)
		}
		if len(userIDs) > 0 {
			var count int
			if err := a.pool.QueryRow(ctx, `
				SELECT count(*) FROM tenant_memberships tm JOIN users u ON u.id=tm.user_id
				WHERE tm.tenant_id=$1 AND tm.status='active' AND u.status='active' AND tm.user_id = ANY($2::uuid[])`,
				tenantID, userIDs).Scan(&count); err != nil {
				a.fail(w, r, err)
				return
			}
			if count != len(userIDs) {
				a.fail(w, r, invalid("user_ids", "INVALID", "Recipients must be active members of this organization."))
				return
			}
		}
	}

	before := map[string]any{}
	err = database.WithTx(ctx, a.pool, func(tx pgx.Tx) error {
		var exEnabled *bool
		var exChannelsRaw []byte
		var exTemplate *string
		var exRecipients bool
		err := tx.QueryRow(ctx, `
			SELECT enabled, channels, template_key, recipients_customized
			FROM organization_notification_settings WHERE tenant_id=$1 AND event_key=$2`, tenantID, key).
			Scan(&exEnabled, &exChannelsRaw, &exTemplate, &exRecipients)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		existingRoles := []string{}
		roleRows, err := tx.Query(ctx, `SELECT role_code FROM notification_recipient_rules WHERE tenant_id=$1 AND event_key=$2 ORDER BY role_code`, tenantID, key)
		if err != nil {
			return err
		}
		for roleRows.Next() {
			var role string
			if err := roleRows.Scan(&role); err != nil {
				roleRows.Close()
				return err
			}
			existingRoles = append(existingRoles, role)
		}
		roleRows.Close()
		existingUsers := []string{}
		userRows, err := tx.Query(ctx, `SELECT user_id::text FROM notification_recipient_users WHERE tenant_id=$1 AND event_key=$2 ORDER BY user_id`, tenantID, key)
		if err != nil {
			return err
		}
		for userRows.Next() {
			var id string
			if err := userRows.Scan(&id); err != nil {
				userRows.Close()
				return err
			}
			existingUsers = append(existingUsers, id)
		}
		userRows.Close()
		before = map[string]any{"enabled": exEnabled, "channels": json.RawMessage(exChannelsRaw),
			"template_key": exTemplate, "recipients_customized": exRecipients,
			"role_codes": existingRoles, "user_ids": existingUsers}

		finalEnabled := exEnabled
		if in.Enabled != nil {
			value := *in.Enabled
			finalEnabled = &value
		}
		if def.Mandatory && finalEnabled != nil && !*finalEnabled {
			return invalid("enabled", "MANDATORY", "This notification is mandatory and cannot be disabled.")
		}
		finalRecipients := exRecipients || in.RoleCodes != nil || in.UserIDs != nil
		finalChannelsRaw := exChannelsRaw
		channelsParam := any(nil)
		if in.Channels != nil {
			if len(finalChannels) == 0 {
				finalChannelsRaw = nil
			} else {
				finalChannelsRaw, _ = json.Marshal(finalChannels)
			}
		}
		if len(finalChannelsRaw) > 0 {
			channelsParam = string(finalChannelsRaw)
		}
		templateToStore := exTemplate
		if in.TemplateKey != nil {
			templateToStore = finalTemplate
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO organization_notification_settings
				(tenant_id, event_key, enabled, channels, template_key, recipients_customized, updated_by, updated_at)
			VALUES ($1,$2,$3,$4::jsonb,$5,$6,$7,now())
			ON CONFLICT (tenant_id, event_key) DO UPDATE SET
				enabled=EXCLUDED.enabled, channels=EXCLUDED.channels, template_key=EXCLUDED.template_key,
				recipients_customized=EXCLUDED.recipients_customized, updated_by=EXCLUDED.updated_by, updated_at=now()`,
			tenantID, key, finalEnabled, channelsParam, templateToStore, finalRecipients, p.User.ID); err != nil {
			return err
		}
		if in.RoleCodes != nil {
			if _, err := tx.Exec(ctx, `DELETE FROM notification_recipient_rules WHERE tenant_id=$1 AND event_key=$2`, tenantID, key); err != nil {
				return err
			}
			for _, role := range roleCodes {
				if _, err := tx.Exec(ctx, `
					INSERT INTO notification_recipient_rules (tenant_id, event_key, role_code, created_by)
					VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, tenantID, key, role, p.User.ID); err != nil {
					return err
				}
			}
		}
		if in.UserIDs != nil {
			if _, err := tx.Exec(ctx, `DELETE FROM notification_recipient_users WHERE tenant_id=$1 AND event_key=$2`, tenantID, key); err != nil {
				return err
			}
			for _, userID := range userIDs {
				if _, err := tx.Exec(ctx, `
					INSERT INTO notification_recipient_users (tenant_id, event_key, user_id, created_by)
					VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, tenantID, key, userID, p.User.ID); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	res, _ := notifications.Resolve(ctx, a.pool, tenantID, key)
	after := map[string]any{"enabled": res.Enabled, "channels": res.Channels, "template_key": res.TemplateKey,
		"role_codes": res.Roles, "user_ids": res.Users, "recipients_customized": res.RecipientsSet,
		"customer_enabled": res.CustomerEnabled}
	a.recordTenantNotificationAudit(r, p, "notification.organization_event_updated", "organization_notification_event", key, before, after)
	writeData(w, http.StatusOK, map[string]any{
		"event_key": key, "effective_enabled": res.Enabled, "effective_channels": res.Channels,
		"effective_roles": res.Roles, "effective_users": res.Users, "effective_template_key": res.TemplateKey,
		"effective_customer_enabled": res.CustomerEnabled, "recipients_customized": res.RecipientsSet,
	}, nil)
}

func (a *API) handleUpdateOrganizationCustomerNotification(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.notifications") {
		return
	}
	key := r.PathValue("key")
	def, err := notifications.LoadEvent(r.Context(), a.pool, key)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !def.Registered {
		a.fail(w, r, errNotFound)
		return
	}
	if !def.Enabled {
		a.fail(w, r, invalid("event_key", "GLOBAL_DISABLED", "This notification event is disabled globally by Super Admin."))
		return
	}
	if !def.OrgCustomizable {
		a.fail(w, r, invalid("event_key", "LOCKED", "This notification policy is controlled by Super Admin."))
		return
	}
	if !def.CustomerSupported {
		a.fail(w, r, invalid("event_key", "CUSTOMER_UNSUPPORTED", "Customer notifications are not supported for this event."))
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	tenantID := p.ActiveTenant.ID
	var before *bool
	err = a.pool.QueryRow(ctx, `
		SELECT enabled FROM organization_customer_notifications WHERE tenant_id=$1 AND event_key=$2`, tenantID, key).Scan(&before)
	if err != nil && err != pgx.ErrNoRows {
		a.fail(w, r, err)
		return
	}
	if in.Enabled == nil {
		_, err = a.pool.Exec(ctx, `DELETE FROM organization_customer_notifications WHERE tenant_id=$1 AND event_key=$2`, tenantID, key)
	} else {
		_, err = a.pool.Exec(ctx, `
			INSERT INTO organization_customer_notifications (tenant_id, event_key, enabled, updated_by, updated_at)
			VALUES ($1,$2,$3,$4,now())
			ON CONFLICT (tenant_id, event_key) DO UPDATE SET enabled=EXCLUDED.enabled,
				updated_by=EXCLUDED.updated_by, updated_at=now()`, tenantID, key, *in.Enabled, p.User.ID)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	res, _ := notifications.Resolve(ctx, a.pool, tenantID, key)
	a.recordTenantNotificationAudit(r, p, "notification.customer_event_updated", "organization_customer_notification", key,
		map[string]any{"enabled": before}, map[string]any{"enabled": res.CustomerEnabled, "override": in.Enabled})
	writeData(w, http.StatusOK, map[string]any{"event_key": key, "effective_customer_enabled": res.CustomerEnabled}, nil)
}

func (a *API) handleUpdateOrganizationNotificationTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.notifications") {
		return
	}
	key := r.PathValue("key")
	ctx := r.Context()
	tenantID := p.ActiveTenant.ID
	allowed, planCode, err := a.notificationTemplateEditingAllowed(ctx, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !allowed {
		writeError(w, r, http.StatusForbidden, "PLAN_FEATURE_DISABLED",
			"Notification template editing is not enabled on the current plan"+planCodeSuffix(planCode)+". Contact Super Admin to enable it for this plan.")
		return
	}
	def, err := notifications.LoadEvent(ctx, a.pool, key)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !def.Registered {
		a.fail(w, r, errNotFound)
		return
	}
	if !def.OrgCustomizable {
		a.fail(w, r, invalid("event_key", "LOCKED", "Template customization is locked by Super Admin for this event."))
		return
	}
	res, err := notifications.Resolve(ctx, a.pool, tenantID, key)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tpl, err := notifications.LoadTemplateForEvent(ctx, a.pool, tenantID, key, def, res)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tpl.IsProtected || !tpl.Customizable {
		a.fail(w, r, invalid("template", "LOCKED", "This template is protected and cannot be customized by organizations."))
		return
	}
	var in struct {
		Subject  string `json:"subject"`
		HTMLBody string `json:"html_body"`
		TextBody string `json:"text_body"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := notifications.ValidateTemplate(in.Subject, in.HTMLBody, in.TextBody); err != nil {
		a.fail(w, r, invalid("template", "INVALID", err.Error()))
		return
	}
	before, _ := queryOneMap(ctx, a.pool, `
		SELECT subject, html_body, text_body FROM organization_notification_templates
		WHERE tenant_id=$1 AND event_key=$2`, tenantID, key)
	if before == nil {
		before = map[string]any{}
	}
	changeID, err := a.submitNotificationTemplateChange(ctx, tenantID, p.User.ID, key, "update", in.Subject, in.HTMLBody, in.TextBody)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.recordTenantNotificationAudit(r, p, "notification.organization_template_change_requested", "organization_notification_template_change", changeID,
		map[string]any{"event_key": key, "subject": before["subject"], "has_override": len(before) > 0},
		map[string]any{"event_key": key, "action": "update", "status": "pending", "subject": in.Subject, "has_override": len(before) > 0})
	writeData(w, http.StatusOK, map[string]any{
		"event_key": key, "status": "pending_approval", "change_id": changeID,
		"action": "update", "subject": in.Subject, "html_body": in.HTMLBody, "text_body": in.TextBody,
		"variables": notifications.TemplateVariables(in.Subject + "\n" + in.HTMLBody + "\n" + in.TextBody),
	}, nil)
}

func (a *API) handleDeleteOrganizationNotificationTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.notifications") {
		return
	}
	key := r.PathValue("key")
	ctx := r.Context()
	tenantID := p.ActiveTenant.ID
	allowed, planCode, err := a.notificationTemplateEditingAllowed(ctx, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !allowed {
		writeError(w, r, http.StatusForbidden, "PLAN_FEATURE_DISABLED",
			"Notification template editing is not enabled on the current plan"+planCodeSuffix(planCode)+". Contact Super Admin to enable it for this plan.")
		return
	}
	def, err := notifications.LoadEvent(ctx, a.pool, key)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !def.Registered {
		a.fail(w, r, errNotFound)
		return
	}
	live, _ := queryOneMap(ctx, a.pool, `
		SELECT subject FROM organization_notification_templates WHERE tenant_id=$1 AND event_key=$2`, tenantID, key)
	changeID, err := a.submitNotificationTemplateChange(ctx, tenantID, p.User.ID, key, "reset", "", "", "")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.recordTenantNotificationAudit(r, p, "notification.organization_template_change_requested", "organization_notification_template_change", changeID,
		map[string]any{"event_key": key, "subject": live["subject"], "has_override": live != nil},
		map[string]any{"event_key": key, "action": "reset", "status": "pending", "has_override": false})
	writeData(w, http.StatusOK, map[string]any{
		"event_key": key, "status": "pending_approval", "change_id": changeID, "action": "reset",
	}, nil)
}

func planCodeSuffix(planCode string) string {
	if strings.TrimSpace(planCode) == "" {
		return ""
	}
	return " (" + strings.TrimSpace(planCode) + ")"
}

func (a *API) handlePreviewOrganizationNotification(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.notifications") {
		return
	}
	key := r.PathValue("key")
	ctx := r.Context()
	tenantID := p.ActiveTenant.ID
	def, err := notifications.LoadEvent(ctx, a.pool, key)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !def.Registered {
		a.fail(w, r, errNotFound)
		return
	}
	res, err := notifications.Resolve(ctx, a.pool, tenantID, key)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tpl, err := notifications.LoadTemplateForEvent(ctx, a.pool, tenantID, key, def, res)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var in struct {
		Subject  *string        `json:"subject"`
		HTMLBody *string        `json:"html_body"`
		TextBody *string        `json:"text_body"`
		Data     map[string]any `json:"data"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &in); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if in.Subject != nil {
		tpl.Subject = *in.Subject
	}
	if in.HTMLBody != nil {
		tpl.HTMLBody = *in.HTMLBody
	}
	if in.TextBody != nil {
		tpl.TextBody = *in.TextBody
	}
	data := notifications.SampleTemplateData()
	data["event_name"] = def.Name
	data["event_description"] = def.Description
	data["notification_title"] = def.Name
	if origin, _ := data["organization_name"].(string); origin != "" {
		data["organization_name"] = origin
	}
	for k, value := range in.Data {
		data[k] = value
	}
	if orgName, ok := data["organization_name"]; !ok || orgName == "Sample Workspace" {
		data["organization_name"] = p.ActiveTenant.DisplayName
	}
	subject, htmlBody, textBody, err := notifications.RenderNotification(tpl, data, a.notificationBranding(ctx, tenantID), time.Now().UTC())
	if err != nil {
		a.fail(w, r, invalid("template", "INVALID", err.Error()))
		return
	}
	templateEditingAllowed, planCode, err := a.notificationTemplateEditingAllowed(ctx, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"subject": subject, "html": htmlBody, "text": textBody,
		"variables":          notifications.TemplateVariables(tpl.Subject + "\n" + tpl.HTMLBody + "\n" + tpl.TextBody),
		"template_protected": tpl.IsProtected, "template_customizable": tpl.Customizable,
		"template_editing_allowed":   templateEditingAllowed,
		"template_editing_plan_code": planCode,
		"template_editing_feature":   notificationTemplateCustomizationFeature,
		"event_key":                  key, "template_key": tpl.Key,
		"template_subject": tpl.Subject, "template_html_body": tpl.HTMLBody, "template_text_body": tpl.TextBody,
	}, nil)
}

func (a *API) handleOrganizationNotificationHistory(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.notifications") {
		return
	}
	rows, err := a.listNotificationDeliveries(r.Context(), p.ActiveTenant.ID,
		strings.TrimSpace(r.URL.Query().Get("status")), strings.TrimSpace(r.URL.Query().Get("channel")),
		strings.TrimSpace(r.URL.Query().Get("event_key")), notificationLimit(r, 100, 200))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handleOrganizationRetryNotificationDelivery(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.notifications") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	source, ok, err := a.retryNotificationDelivery(r.Context(), id, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !ok {
		a.fail(w, r, errNotFound)
		return
	}
	a.recordTenantNotificationAudit(r, p, "notification.delivery_retried", "notification_"+source, id, nil,
		map[string]any{"source": source, "status": "queued"})
	writeData(w, http.StatusOK, map[string]any{"id": id, "source": source, "status": "queued"}, nil)
}
