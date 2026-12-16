package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/mail"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/notifications"
)

// ---------------------------------------------------------------------------
// Super Admin: overview, events and global policies
// ---------------------------------------------------------------------------

func (a *API) handlePlatformNotificationOverview(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	ctx := r.Context()
	stats := map[string]any{}
	var events, mandatoryEvents, templates, activeTemplates, configuredOrgs, customerOverrides int
	_ = a.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE mandatory) FROM notification_events`).Scan(&events, &mandatoryEvents)
	_ = a.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE is_active) FROM notification_templates`).Scan(&templates, &activeTemplates)
	_ = a.pool.QueryRow(ctx, `SELECT count(DISTINCT tenant_id) FROM organization_notification_settings`).Scan(&configuredOrgs)
	_ = a.pool.QueryRow(ctx, `SELECT count(DISTINCT tenant_id) FROM organization_customer_notifications`).Scan(&customerOverrides)
	stats["events"] = events
	stats["mandatory_events"] = mandatoryEvents
	stats["templates"] = templates
	stats["active_templates"] = activeTemplates
	stats["configured_organizations"] = configuredOrgs
	stats["customer_configured_organizations"] = customerOverrides

	var queued, processing, sent, failed, deadLetters int
	_ = a.pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE status='queued'),
		       count(*) FILTER (WHERE status='processing'),
		       count(*) FILTER (WHERE status='sent'),
		       count(*) FILTER (WHERE status='failed'),
		       count(*) FILTER (WHERE status='dead_letter')
		FROM notification_queue`).Scan(&queued, &processing, &sent, &failed, &deadLetters)
	stats["queue"] = map[string]int{"queued": queued, "processing": processing, "sent": sent, "failed": failed, "dead_letter": deadLetters}

	var dQueued, dProcessing, dSent, dFailed int
	_ = a.pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE status='queued'),
		       count(*) FILTER (WHERE status='processing'),
		       count(*) FILTER (WHERE status IN ('sent','delivered')),
		       count(*) FILTER (WHERE status='failed')
		FROM notification_deliveries`).Scan(&dQueued, &dProcessing, &dSent, &dFailed)
	stats["staff_deliveries"] = map[string]int{"queued": dQueued, "processing": dProcessing, "sent": dSent, "failed": dFailed}

	providers, _ := queryMaps(ctx, a.pool, `
		SELECT provider, enabled, from_name, from_email, reply_to, (config_sealed IS NOT NULL) AS has_credentials, updated_at
		FROM notification_provider_configs ORDER BY provider`)
	stats["providers"] = providers
	stats["env_email_configured"] = a.cfg.EmailEnabled()

	recent, _ := a.listNotificationDeliveries(ctx, "", "", "", "", 12)
	failures, _ := a.listNotificationDeliveries(ctx, "", "failed", "", "", 5)
	dead, _ := a.listNotificationDeliveries(ctx, "", "dead_letter", "", "", 5)
	stats["recent_deliveries"] = recent
	stats["recent_failures"] = append(failures, dead...)
	writeData(w, http.StatusOK, stats, nil)
}

func (a *API) handlePlatformNotificationEvents(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT e.key, e.name, e.description, e.module, e.category, e.allowed_channels, e.default_channels,
		       e.default_recipient_roles, e.default_template_key, e.enabled, e.mandatory, e.org_customizable,
		       e.customer_supported, e.default_customer_enabled, e.priority, e.sort_order, e.updated_at,
		       (SELECT count(*) FROM organization_notification_settings s WHERE s.event_key=e.key) AS org_overrides,
		       (SELECT count(*) FROM organization_customer_notifications c WHERE c.event_key=e.key AND c.enabled IS NOT NULL) AS customer_overrides
		FROM notification_events e ORDER BY e.sort_order, e.key`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handlePlatformCreateNotificationEvent(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var in struct {
		Key                    string   `json:"key"`
		Name                   string   `json:"name"`
		Description            string   `json:"description"`
		Module                 string   `json:"module"`
		Category               string   `json:"category"`
		AllowedChannels        []string `json:"allowed_channels"`
		DefaultChannels        []string `json:"default_channels"`
		DefaultRecipientRoles  []string `json:"default_recipient_roles"`
		DefaultTemplateKey     string   `json:"default_template_key"`
		Enabled                *bool    `json:"enabled"`
		Mandatory              bool     `json:"mandatory"`
		OrgCustomizable        *bool    `json:"org_customizable"`
		CustomerSupported      bool     `json:"customer_supported"`
		DefaultCustomerEnabled bool     `json:"default_customer_enabled"`
		Priority               string   `json:"priority"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	in.Key = strings.TrimSpace(in.Key)
	in.Name = strings.TrimSpace(in.Name)
	if !validNotificationEventKey(in.Key) {
		a.fail(w, r, invalid("key", "INVALID", "Use a lowercase dot-separated event key such as order.created."))
		return
	}
	if in.Name == "" || len(in.Name) > 160 {
		a.fail(w, r, invalid("name", "REQUIRED", "Event name is required."))
		return
	}
	if existing, _ := notifications.LoadEvent(r.Context(), a.pool, in.Key); existing.Registered {
		a.fail(w, r, invalid("key", "EXISTS", "A notification event with this key already exists."))
		return
	}
	if len(in.AllowedChannels) == 0 {
		in.AllowedChannels = append([]string(nil), notificationChannels...)
	}
	allowed, err := validChannelList(in.AllowedChannels)
	if err != nil || len(allowed) == 0 {
		a.fail(w, r, invalid("allowed_channels", "INVALID", "Allowed channels are invalid."))
		return
	}
	if len(in.DefaultChannels) == 0 {
		in.DefaultChannels = []string{"in_app"}
	}
	defaults, err := validChannelList(in.DefaultChannels)
	if err != nil || len(defaults) == 0 {
		a.fail(w, r, invalid("default_channels", "INVALID", "Default channels are invalid."))
		return
	}
	for _, channel := range defaults {
		if !notificationContainsString(allowed, channel) {
			a.fail(w, r, invalid("default_channels", "INVALID", "Default channels must be included in allowed channels."))
			return
		}
	}
	if len(in.DefaultRecipientRoles) == 0 {
		in.DefaultRecipientRoles = []string{"owner", "manager"}
	}
	in.DefaultRecipientRoles = sanitizeRoleCodes(in.DefaultRecipientRoles)
	if in.DefaultTemplateKey != "" {
		if _, err := a.notificationTemplateByIDOrKey(r.Context(), in.DefaultTemplateKey); err != nil {
			a.fail(w, r, invalid("default_template_key", "NOT_FOUND", "Default template was not found."))
			return
		}
	}
	if in.Priority == "" {
		in.Priority = "normal"
	}
	if !validPriority(in.Priority) {
		a.fail(w, r, invalid("priority", "INVALID", "Priority must be urgent, high, normal or low."))
		return
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	customizable := true
	if in.OrgCustomizable != nil {
		customizable = *in.OrgCustomizable
	}
	if in.Mandatory && !enabled {
		a.fail(w, r, invalid("enabled", "INVALID", "A mandatory event cannot be globally disabled."))
		return
	}
	if !in.CustomerSupported {
		in.DefaultCustomerEnabled = false
	}
	allowedJSON, _ := json.Marshal(allowed)
	defaultsJSON, _ := json.Marshal(defaults)
	rolesJSON, _ := json.Marshal(in.DefaultRecipientRoles)
	_, err = a.pool.Exec(r.Context(), `
		INSERT INTO notification_events
			(key, name, description, module, category, allowed_channels, default_channels,
			 default_recipient_roles, default_template_key, enabled, mandatory, org_customizable,
			 customer_supported, default_customer_enabled, priority)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10,$11,$12,$13,$14,$15)`,
		in.Key, in.Name, strings.TrimSpace(in.Description), defaultString(strings.TrimSpace(in.Module), "general"),
		defaultString(strings.TrimSpace(in.Category), "general"), allowedJSON, defaultsJSON, rolesJSON,
		in.DefaultTemplateKey, enabled, in.Mandatory, customizable, in.CustomerSupported, in.DefaultCustomerEnabled, in.Priority)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.recordNotificationAudit(r, p, "notification.event_created", "notification_event", in.Key, nil, in)
	writeData(w, http.StatusCreated, in, nil)
}

func sanitizeRoleCodes(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" || seen[value] || len(value) > 60 {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func validPriority(value string) bool {
	switch value {
	case "urgent", "high", "normal", "low":
		return true
	}
	return false
}

func (a *API) notificationTemplateByIDOrKey(ctx context.Context, keyOrID string) (notifications.Template, error) {
	if _, err := uuid.Parse(keyOrID); err == nil {
		if tpl, err := a.notificationTemplateByID(ctx, keyOrID); err == nil {
			return tpl, nil
		}
	}
	var tpl notifications.Template
	err := a.pool.QueryRow(ctx, `
		SELECT key, name, subject, html_body, text_body, is_active, is_protected, customizable, current_version
		FROM notification_templates WHERE key=$1`, keyOrID).
		Scan(&tpl.Key, &tpl.Name, &tpl.Subject, &tpl.HTMLBody, &tpl.TextBody, &tpl.IsActive,
			&tpl.IsProtected, &tpl.Customizable, &tpl.CurrentVersion)
	return tpl, err
}

func (a *API) handlePlatformUpdateNotificationEvent(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	key := r.PathValue("key")
	before, err := notifications.LoadEvent(r.Context(), a.pool, key)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !before.Registered {
		a.fail(w, r, errNotFound)
		return
	}
	var in struct {
		Name                   *string   `json:"name"`
		Description            *string   `json:"description"`
		Module                 *string   `json:"module"`
		Category               *string   `json:"category"`
		AllowedChannels        *[]string `json:"allowed_channels"`
		DefaultChannels        *[]string `json:"default_channels"`
		DefaultRecipientRoles  *[]string `json:"default_recipient_roles"`
		DefaultTemplateKey     *string   `json:"default_template_key"`
		Enabled                *bool     `json:"enabled"`
		Mandatory              *bool     `json:"mandatory"`
		OrgCustomizable        *bool     `json:"org_customizable"`
		CustomerSupported      *bool     `json:"customer_supported"`
		DefaultCustomerEnabled *bool     `json:"default_customer_enabled"`
		Priority               *string   `json:"priority"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	next := before
	if in.Name != nil {
		next.Name = strings.TrimSpace(*in.Name)
	}
	if in.Description != nil {
		next.Description = strings.TrimSpace(*in.Description)
	}
	if in.Module != nil {
		next.Module = defaultString(strings.TrimSpace(*in.Module), "general")
	}
	if in.Category != nil {
		next.Category = defaultString(strings.TrimSpace(*in.Category), "general")
	}
	if in.AllowedChannels != nil {
		allowed, err := validChannelList(*in.AllowedChannels)
		if err != nil || len(allowed) == 0 {
			a.fail(w, r, invalid("allowed_channels", "INVALID", "Allowed channels are invalid."))
			return
		}
		next.AllowedChannels = allowed
	}
	if in.DefaultChannels != nil {
		defaults, err := validChannelList(*in.DefaultChannels)
		if err != nil || len(defaults) == 0 {
			a.fail(w, r, invalid("default_channels", "INVALID", "Default channels are invalid."))
			return
		}
		next.DefaultChannels = defaults
	}
	for _, channel := range next.DefaultChannels {
		if !notificationContainsString(next.AllowedChannels, channel) {
			a.fail(w, r, invalid("default_channels", "INVALID", "Default channels must be included in allowed channels."))
			return
		}
	}
	if in.DefaultRecipientRoles != nil {
		next.DefaultRoles = sanitizeRoleCodes(*in.DefaultRecipientRoles)
		if len(next.DefaultRoles) == 0 {
			next.DefaultRoles = []string{"owner", "manager"}
		}
	}
	if in.DefaultTemplateKey != nil {
		next.DefaultTemplateKey = strings.TrimSpace(*in.DefaultTemplateKey)
		if next.DefaultTemplateKey != "" {
			if _, err := a.notificationTemplateByIDOrKey(r.Context(), next.DefaultTemplateKey); err != nil {
				a.fail(w, r, invalid("default_template_key", "NOT_FOUND", "Default template was not found."))
				return
			}
		}
	}
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}
	if in.Mandatory != nil {
		next.Mandatory = *in.Mandatory
	}
	if in.OrgCustomizable != nil {
		next.OrgCustomizable = *in.OrgCustomizable
	}
	if in.CustomerSupported != nil {
		next.CustomerSupported = *in.CustomerSupported
	}
	if in.DefaultCustomerEnabled != nil {
		next.DefaultCustomerEnabled = *in.DefaultCustomerEnabled
	}
	if in.Priority != nil {
		next.Priority = *in.Priority
	}
	if next.Name == "" || len(next.Name) > 160 {
		a.fail(w, r, invalid("name", "REQUIRED", "Event name is required."))
		return
	}
	if !validPriority(next.Priority) {
		a.fail(w, r, invalid("priority", "INVALID", "Priority must be urgent, high, normal or low."))
		return
	}
	if next.Mandatory && !next.Enabled {
		a.fail(w, r, invalid("enabled", "INVALID", "A mandatory event cannot be globally disabled."))
		return
	}
	if !next.CustomerSupported {
		next.DefaultCustomerEnabled = false
	}
	allowedJSON, _ := json.Marshal(next.AllowedChannels)
	defaultsJSON, _ := json.Marshal(next.DefaultChannels)
	rolesJSON, _ := json.Marshal(next.DefaultRoles)
	_, err = a.pool.Exec(r.Context(), `
		UPDATE notification_events SET name=$2, description=$3, module=$4, category=$5,
		       allowed_channels=$6, default_channels=$7, default_recipient_roles=$8,
		       default_template_key=NULLIF($9,''), enabled=$10, mandatory=$11, org_customizable=$12,
		       customer_supported=$13, default_customer_enabled=$14, priority=$15, updated_at=now()
		WHERE key=$1`,
		key, next.Name, next.Description, next.Module, next.Category, allowedJSON, defaultsJSON, rolesJSON,
		next.DefaultTemplateKey, next.Enabled, next.Mandatory, next.OrgCustomizable,
		next.CustomerSupported, next.DefaultCustomerEnabled, next.Priority)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.recordNotificationAudit(r, p, "notification.event_updated", "notification_event", key, before, next)
	writeData(w, http.StatusOK, next, nil)
}

// ---------------------------------------------------------------------------
// Super Admin: HTML templates, versions, preview and test
// ---------------------------------------------------------------------------

func (a *API) handlePlatformNotificationTemplates(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT t.id::text AS id, t.key, t.name, t.category, t.event_key, t.subject, t.html_body, t.text_body,
		       t.is_active, t.is_system, t.is_protected, t.customizable, t.current_version,
		       t.created_at, t.updated_at, COALESCE(u.display_name,'System') AS updated_by_name
		FROM notification_templates t LEFT JOIN users u ON u.id=t.updated_by
		ORDER BY t.category, t.name`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for _, row := range rows {
		cleanTemplateVariables(row)
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handlePlatformCreateNotificationTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var in struct {
		Key          string `json:"key"`
		Name         string `json:"name"`
		Category     string `json:"category"`
		EventKey     string `json:"event_key"`
		Subject      string `json:"subject"`
		HTMLBody     string `json:"html_body"`
		TextBody     string `json:"text_body"`
		IsActive     *bool  `json:"is_active"`
		IsProtected  bool   `json:"is_protected"`
		Customizable *bool  `json:"customizable"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	in.Key = strings.ToLower(strings.TrimSpace(in.Key))
	in.Name = strings.TrimSpace(in.Name)
	if !validNotificationTemplateKey(in.Key) {
		a.fail(w, r, invalid("key", "INVALID", "Use lowercase letters, numbers, underscores or hyphens for the template key."))
		return
	}
	if in.Name == "" || len(in.Name) > 160 {
		a.fail(w, r, invalid("name", "REQUIRED", "Template name is required."))
		return
	}
	if err := notifications.ValidateTemplate(in.Subject, in.HTMLBody, in.TextBody); err != nil {
		a.fail(w, r, invalid("template", "INVALID", err.Error()))
		return
	}
	var exists bool
	_ = a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM notification_templates WHERE key=$1)`, in.Key).Scan(&exists)
	if exists {
		a.fail(w, r, invalid("key", "EXISTS", "A template with this key already exists."))
		return
	}
	if in.EventKey != "" {
		def, _ := notifications.LoadEvent(r.Context(), a.pool, in.EventKey)
		if !def.Registered {
			a.fail(w, r, invalid("event_key", "NOT_FOUND", "Notification event was not found."))
			return
		}
	}
	active := true
	if in.IsActive != nil {
		active = *in.IsActive
	}
	customizable := true
	if in.Customizable != nil {
		customizable = *in.Customizable
	}
	tx, err := a.pool.Begin(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(r.Context())) }()
	var id string
	err = tx.QueryRow(r.Context(), `
		INSERT INTO notification_templates
			(key, name, category, event_key, subject, html_body, text_body, is_active, is_system,
			 is_protected, customizable, current_version, created_by, updated_by)
		VALUES ($1,$2,$3,NULLIF($4,''),$5,$6,$7,$8,FALSE,$9,$10,1,$11,$11)
		RETURNING id`,
		in.Key, in.Name, defaultString(strings.TrimSpace(in.Category), "general"), in.EventKey,
		in.Subject, in.HTMLBody, in.TextBody, active, in.IsProtected, customizable, p.User.ID).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `
		INSERT INTO notification_template_versions (template_id, version, subject, html_body, text_body, created_by)
		VALUES ($1,1,$2,$3,$4,$5)`, id, in.Subject, in.HTMLBody, in.TextBody, p.User.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		a.fail(w, r, err)
		return
	}
	a.recordNotificationAudit(r, p, "notification.template_created", "notification_template", id, nil,
		map[string]any{"key": in.Key, "name": in.Name, "subject": in.Subject})
	writeData(w, http.StatusCreated, map[string]any{
		"id": id, "key": in.Key, "name": in.Name, "category": defaultString(in.Category, "general"),
		"event_key": in.EventKey, "subject": in.Subject, "html_body": in.HTMLBody, "text_body": in.TextBody,
		"is_active": active, "is_protected": in.IsProtected, "customizable": customizable, "current_version": 1,
	}, nil)
}

func (a *API) handlePlatformGetNotificationTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	row, err := queryOneMap(r.Context(), a.pool, `
		SELECT t.id::text AS id, t.key, t.name, t.category, t.event_key, t.subject, t.html_body, t.text_body,
		       t.is_active, t.is_system, t.is_protected, t.customizable, t.current_version,
		       t.created_at, t.updated_at
		FROM notification_templates t WHERE t.id=$1`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	cleanTemplateVariables(row)
	versions, _ := queryMaps(r.Context(), a.pool, `
		SELECT v.id::text AS id, v.version, v.subject, v.created_at,
		       COALESCE(u.display_name,'System') AS created_by_name
		FROM notification_template_versions v LEFT JOIN users u ON u.id=v.created_by
		WHERE v.template_id=$1 ORDER BY v.version DESC LIMIT 50`, id)
	row["versions"] = versions
	writeData(w, http.StatusOK, row, nil)
}

func (a *API) handlePlatformUpdateNotificationTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	existing, err := a.notificationTemplateByID(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	before, _ := queryOneMap(r.Context(), a.pool, `SELECT key, name, category, event_key, subject, html_body, text_body, is_active, is_protected, customizable FROM notification_templates WHERE id=$1`, id)
	var in struct {
		Name         *string `json:"name"`
		Category     *string `json:"category"`
		EventKey     *string `json:"event_key"`
		Subject      *string `json:"subject"`
		HTMLBody     *string `json:"html_body"`
		TextBody     *string `json:"text_body"`
		IsActive     *bool   `json:"is_active"`
		IsProtected  *bool   `json:"is_protected"`
		Customizable *bool   `json:"customizable"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	next := existing
	name := existing.Name
	category := existing.Category
	eventKey := ""
	if value, ok := before["event_key"].(string); ok {
		eventKey = value
	}
	active, protected, customizable := existing.IsActive, existing.IsProtected, existing.Customizable
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
	}
	if in.Category != nil {
		category = defaultString(strings.TrimSpace(*in.Category), "general")
	}
	if in.EventKey != nil {
		eventKey = strings.TrimSpace(*in.EventKey)
	}
	if in.Subject != nil {
		next.Subject = *in.Subject
	}
	if in.HTMLBody != nil {
		next.HTMLBody = *in.HTMLBody
	}
	if in.TextBody != nil {
		next.TextBody = *in.TextBody
	}
	if in.IsActive != nil {
		active = *in.IsActive
	}
	if in.IsProtected != nil {
		protected = *in.IsProtected
	}
	if in.Customizable != nil {
		customizable = *in.Customizable
	}
	if name == "" || len(name) > 160 {
		a.fail(w, r, invalid("name", "REQUIRED", "Template name is required."))
		return
	}
	if eventKey != "" {
		def, _ := notifications.LoadEvent(r.Context(), a.pool, eventKey)
		if !def.Registered {
			a.fail(w, r, invalid("event_key", "NOT_FOUND", "Notification event was not found."))
			return
		}
	}
	if err := notifications.ValidateTemplate(next.Subject, next.HTMLBody, next.TextBody); err != nil {
		a.fail(w, r, invalid("template", "INVALID", err.Error()))
		return
	}
	contentChanged := next.Subject != existing.Subject || next.HTMLBody != existing.HTMLBody || next.TextBody != existing.TextBody
	version := existing.CurrentVersion
	if contentChanged {
		version++
	}
	tx, err := a.pool.Begin(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(r.Context())) }()
	if _, err := tx.Exec(r.Context(), `
		UPDATE notification_templates SET name=$2, category=$3, event_key=NULLIF($4,''), subject=$5,
		       html_body=$6, text_body=$7, is_active=$8, is_protected=$9, customizable=$10,
		       current_version=$11, updated_by=$12, updated_at=now()
		WHERE id=$1`,
		id, name, category, eventKey, next.Subject, next.HTMLBody, next.TextBody, active, protected,
		customizable, version, p.User.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	if contentChanged {
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO notification_template_versions (template_id, version, subject, html_body, text_body, created_by)
			VALUES ($1,$2,$3,$4,$5,$6)`, id, version, next.Subject, next.HTMLBody, next.TextBody, p.User.ID); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		a.fail(w, r, err)
		return
	}
	a.recordNotificationAudit(r, p, "notification.template_updated", "notification_template", id, before,
		map[string]any{"name": name, "category": category, "event_key": eventKey, "subject": next.Subject,
			"is_active": active, "is_protected": protected, "customizable": customizable, "version": version})
	row, _ := queryOneMap(r.Context(), a.pool, `
		SELECT id::text AS id, key, name, category, event_key, subject, html_body, text_body, is_active,
		       is_system, is_protected, customizable, current_version, updated_at
		FROM notification_templates WHERE id=$1`, id)
	cleanTemplateVariables(row)
	writeData(w, http.StatusOK, row, nil)
}

func (a *API) handlePlatformDuplicateNotificationTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tpl, err := a.notificationTemplateByID(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	before, _ := queryOneMap(r.Context(), a.pool, `SELECT key, name, category, event_key FROM notification_templates WHERE id=$1`, id)
	var in struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &in); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	newKey := strings.ToLower(strings.TrimSpace(in.Key))
	if newKey == "" {
		newKey = tpl.Key + "_copy_" + strconv.FormatInt(time.Now().Unix(), 36)
	}
	if !validNotificationTemplateKey(newKey) {
		a.fail(w, r, invalid("key", "INVALID", "Template key is invalid."))
		return
	}
	if _, err := a.notificationTemplateByIDOrKey(r.Context(), newKey); err == nil {
		a.fail(w, r, invalid("key", "EXISTS", "A template with this key already exists."))
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = tpl.Name + " (copy)"
	}
	category := "general"
	if value, ok := before["category"].(string); ok && value != "" {
		category = value
	}
	eventKey := ""
	if value, ok := before["event_key"].(string); ok {
		eventKey = value
	}
	tx, err := a.pool.Begin(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(r.Context())) }()
	var newID string
	err = tx.QueryRow(r.Context(), `
		INSERT INTO notification_templates
			(key, name, category, event_key, subject, html_body, text_body, is_active, is_system,
			 is_protected, customizable, current_version, created_by, updated_by)
		VALUES ($1,$2,$3,NULLIF($4,''),$5,$6,$7,FALSE,FALSE,FALSE,TRUE,1,$8,$8)
		RETURNING id`,
		newKey, name, category, eventKey, tpl.Subject, tpl.HTMLBody, tpl.TextBody, p.User.ID).Scan(&newID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `
		INSERT INTO notification_template_versions (template_id, version, subject, html_body, text_body, created_by)
		VALUES ($1,1,$2,$3,$4,$5)`, newID, tpl.Subject, tpl.HTMLBody, tpl.TextBody, p.User.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		a.fail(w, r, err)
		return
	}
	a.recordNotificationAudit(r, p, "notification.template_duplicated", "notification_template", newID,
		map[string]any{"source_id": id, "source_key": tpl.Key}, map[string]any{"key": newKey, "name": name})
	writeData(w, http.StatusCreated, map[string]any{
		"id": newID, "key": newKey, "name": name, "category": category, "event_key": eventKey,
		"subject": tpl.Subject, "html_body": tpl.HTMLBody, "text_body": tpl.TextBody, "is_active": false,
		"current_version": 1,
	}, nil)
}

func (a *API) handlePlatformActivateNotificationTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if _, err := a.notificationTemplateByID(r.Context(), id); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `
		UPDATE notification_templates SET is_active=TRUE, updated_by=$2, updated_at=now() WHERE id=$1`,
		id, p.User.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	a.recordNotificationAudit(r, p, "notification.template_activated", "notification_template", id, nil, map[string]any{"is_active": true})
	row, _ := queryOneMap(r.Context(), a.pool, `
		SELECT id::text AS id, key, name, category, event_key, subject, html_body, text_body, is_active,
		       is_system, is_protected, customizable, current_version, updated_at
		FROM notification_templates WHERE id=$1`, id)
	cleanTemplateVariables(row)
	writeData(w, http.StatusOK, row, nil)
}

func (a *API) handlePlatformNotificationTemplateVersions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT v.id::text AS id, v.template_id::text AS template_id, v.version, v.subject, v.html_body,
		       v.text_body, v.created_at, COALESCE(u.display_name,'System') AS created_by_name
		FROM notification_template_versions v LEFT JOIN users u ON u.id=v.created_by
		WHERE v.template_id=$1 ORDER BY v.version DESC`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handlePlatformPreviewNotificationTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tpl, err := a.notificationTemplateByID(r.Context(), id)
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
	for key, value := range in.Data {
		data[key] = value
	}
	branding := a.notificationBranding(r.Context(), "")
	subject, htmlBody, textBody, err := notifications.RenderNotification(tpl, data, branding, time.Now().UTC())
	if err != nil {
		a.fail(w, r, invalid("template", "INVALID", err.Error()))
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"subject": subject, "html": htmlBody, "text": textBody,
		"variables": notifications.TemplateVariables(tpl.Subject + "\n" + tpl.HTMLBody + "\n" + tpl.TextBody),
	}, nil)
}

func (a *API) handlePlatformTestNotificationTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tpl, err := a.notificationTemplateByID(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var in struct {
		To       string         `json:"to"`
		Subject  *string        `json:"subject"`
		HTMLBody *string        `json:"html_body"`
		TextBody *string        `json:"text_body"`
		Data     map[string]any `json:"data"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	to := strings.TrimSpace(in.To)
	if parsed, err := mail.ParseAddress(to); err != nil || parsed.Address == "" {
		a.fail(w, r, invalid("to", "INVALID", "Enter a valid recipient email address."))
		return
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
	for key, value := range in.Data {
		data[key] = value
	}
	subject, htmlBody, textBody, err := notifications.RenderNotification(tpl, data, a.notificationBranding(r.Context(), ""), time.Now().UTC())
	if err != nil {
		a.fail(w, r, invalid("template", "INVALID", err.Error()))
		return
	}
	a.sendNotificationTestEmail(w, r, p, to, subject, htmlBody, textBody, "notification.template_tested", id, tpl.Key)
}

func (a *API) sendNotificationTestEmail(w http.ResponseWriter, r *http.Request, p identity.Principal, to, subject, htmlBody, textBody, action, entityType, entityID string) {
	sender := a.notificationProviderResolver().Sender(r.Context(), "", "email")
	if sender == nil {
		writeError(w, r, http.StatusConflict, "PROVIDER_NOT_CONFIGURED", "No email provider is configured. Configure and enable one first.")
		return
	}
	sendCtx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	messageID, err := sender.Send(sendCtx, notificationsMessage(to, subject, textBody, htmlBody))
	if err != nil {
		a.recordNotificationAudit(r, p, action, entityType, entityID, nil,
			map[string]any{"to": to, "status": "failed", "error": truncateNotificationError(err)})
		writeError(w, r, http.StatusBadGateway, "PROVIDER_ERROR", "The email provider rejected the message: "+truncateNotificationError(err))
		return
	}
	a.recordNotificationAudit(r, p, action, entityType, entityID, nil,
		map[string]any{"to": to, "status": "sent", "provider": sender.Channel(), "provider_message_id": messageID})
	writeData(w, http.StatusOK, map[string]any{"status": "sent", "provider": sender.Channel(), "provider_message_id": messageID}, nil)
}

func truncateNotificationError(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if len(text) > 300 {
		text = text[:300]
	}
	return text
}

// ---------------------------------------------------------------------------
// Super Admin: provider, sender, branding and delivery settings
// ---------------------------------------------------------------------------

func (a *API) handlePlatformNotificationSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	ctx := r.Context()
	settingsRows, err := queryMaps(ctx, a.pool, `SELECT key, value, updated_at FROM notification_global_settings ORDER BY key`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	settings := map[string]any{}
	for _, row := range settingsRows {
		if key, ok := row["key"].(string); ok {
			settings[key] = row["value"]
		}
	}
	providers, err := queryMaps(ctx, a.pool, `
		SELECT provider, enabled, from_name, from_email, reply_to,
		       (config_sealed IS NOT NULL AND length(config_sealed) > 0) AS has_credentials, updated_at
		FROM notification_provider_configs ORDER BY provider`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"branding": settings["branding"], "delivery": settings["delivery"], "providers": providers,
		"env_email_provider": envEmailProviderLabel(a.cfg), "env_email_configured": a.cfg.EmailEnabled(),
		"api_base_url": a.cfg.FrontendURL,
	}, nil)
}

func envEmailProviderLabel(cfg interface {
	MailjetEnabled() bool
}) string {
	if cfg.MailjetEnabled() {
		return "mailjet"
	}
	return "smtp"
}

func (a *API) handlePlatformUpdateNotificationSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var in struct {
		Branding *notifications.Branding `json:"branding"`
		Delivery *struct {
			RateLimitPerMinute int `json:"rate_limit_per_minute"`
			MaxAttempts        int `json:"max_attempts"`
			BackoffSeconds     int `json:"backoff_seconds"`
			MaxBackoffSeconds  int `json:"max_backoff_seconds"`
		} `json:"delivery"`
		Provider *struct {
			Provider         string            `json:"provider"`
			Enabled          *bool             `json:"enabled"`
			Config           map[string]string `json:"config"`
			FromName         string            `json:"from_name"`
			FromEmail        string            `json:"from_email"`
			ReplyTo          string            `json:"reply_to"`
			ClearCredentials bool              `json:"clear_credentials"`
		} `json:"provider"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	var auditEntries []struct {
		action, entityType, entityID string
		before, after                any
	}
	err := database.WithTx(ctx, a.pool, func(tx pgx.Tx) error {
		if in.Branding != nil {
			branding := notifications.LoadGlobalBranding(ctx, tx)
			if value := strings.TrimSpace(in.Branding.BrandName); value != "" {
				branding.BrandName = value
			}
			if value := strings.TrimSpace(in.Branding.AccentColor); value != "" {
				if !validHexColor(value) {
					return invalid("branding.accent_color", "INVALID", "Accent color must be a hex color such as #0f766e.")
				}
				branding.AccentColor = value
			}
			if value := strings.TrimSpace(in.Branding.LogoURL); value != "" {
				if !validHttpURL(value) {
					return invalid("branding.logo_url", "INVALID", "Logo URL must be an http or https URL.")
				}
				branding.LogoURL = value
			} else {
				branding.LogoURL = ""
			}
			branding.FooterText = strings.TrimSpace(in.Branding.FooterText)
			branding.SupportEmail = strings.TrimSpace(in.Branding.SupportEmail)
			if branding.SupportEmail != "" {
				if _, err := mail.ParseAddress(branding.SupportEmail); err != nil {
					return invalid("branding.support_email", "INVALID", "Support email is invalid.")
				}
			}
			var previousBranding notifications.Branding
			var raw []byte
			_ = tx.QueryRow(ctx, `SELECT value FROM notification_global_settings WHERE key='branding'`).Scan(&raw)
			_ = json.Unmarshal(raw, &previousBranding)
			rawNew, _ := json.Marshal(branding)
			if _, err := tx.Exec(ctx, `
				INSERT INTO notification_global_settings (key, value, updated_by, updated_at)
				VALUES ('branding',$1,$2,now())
				ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_by=EXCLUDED.updated_by, updated_at=now()`,
				rawNew, p.User.ID); err != nil {
				return err
			}
			auditEntries = append(auditEntries, struct {
				action, entityType, entityID string
				before, after                any
			}{"notification.branding_updated", "notification_branding", "branding", previousBranding, branding})
		}
		if in.Delivery != nil {
			current := map[string]any{"rate_limit_per_minute": 60, "max_attempts": 5, "backoff_seconds": 60, "max_backoff_seconds": 1800}
			var raw []byte
			if err := tx.QueryRow(ctx, `SELECT value FROM notification_global_settings WHERE key='delivery'`).Scan(&raw); err == nil {
				_ = json.Unmarshal(raw, &current)
			}
			before := map[string]any{}
			for key, value := range current {
				before[key] = value
			}
			if in.Delivery.RateLimitPerMinute < 1 || in.Delivery.RateLimitPerMinute > 100000 {
				return invalid("delivery.rate_limit_per_minute", "INVALID", "Rate limit must be between 1 and 100000 emails per minute.")
			}
			if in.Delivery.MaxAttempts < 1 || in.Delivery.MaxAttempts > 20 {
				return invalid("delivery.max_attempts", "INVALID", "Maximum attempts must be between 1 and 20.")
			}
			if in.Delivery.BackoffSeconds < 1 || in.Delivery.BackoffSeconds > 86400 {
				return invalid("delivery.backoff_seconds", "INVALID", "Backoff must be between 1 and 86400 seconds.")
			}
			if in.Delivery.MaxBackoffSeconds < in.Delivery.BackoffSeconds || in.Delivery.MaxBackoffSeconds > 86400 {
				return invalid("delivery.max_backoff_seconds", "INVALID", "Maximum backoff must be at least the base backoff and at most 86400 seconds.")
			}
			next := map[string]any{
				"rate_limit_per_minute": in.Delivery.RateLimitPerMinute, "max_attempts": in.Delivery.MaxAttempts,
				"backoff_seconds": in.Delivery.BackoffSeconds, "max_backoff_seconds": in.Delivery.MaxBackoffSeconds,
			}
			rawNew, _ := json.Marshal(next)
			if _, err := tx.Exec(ctx, `
				INSERT INTO notification_global_settings (key, value, updated_by, updated_at)
				VALUES ('delivery',$1,$2,now())
				ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_by=EXCLUDED.updated_by, updated_at=now()`,
				rawNew, p.User.ID); err != nil {
				return err
			}
			auditEntries = append(auditEntries, struct {
				action, entityType, entityID string
				before, after                any
			}{"notification.delivery_settings_updated", "notification_delivery_settings", "delivery", before, next})
		}
		if in.Provider != nil {
			provider := strings.ToLower(strings.TrimSpace(in.Provider.Provider))
			switch provider {
			case "smtp", "mailjet", "webhook", "whatsapp":
			default:
				return invalid("provider.provider", "INVALID", "Provider must be smtp, mailjet, webhook or whatsapp.")
			}
			enabled := false
			if in.Provider.Enabled != nil {
				enabled = *in.Provider.Enabled
			}
			var existingEnabled bool
			var existingSealed []byte
			var existingFromName, existingFromEmail, existingReplyTo string
			exists := true
			err := tx.QueryRow(ctx, `
				SELECT enabled, config_sealed, from_name, from_email, reply_to
				FROM notification_provider_configs WHERE provider=$1`, provider).
				Scan(&existingEnabled, &existingSealed, &existingFromName, &existingFromEmail, &existingReplyTo)
			if err == pgx.ErrNoRows {
				exists = false
			} else if err != nil {
				return err
			}
			config := map[string]string{}
			if exists && len(existingSealed) > 0 && !in.Provider.ClearCredentials {
				plain, err := a.sealer.Open(existingSealed)
				if err != nil {
					return fmt.Errorf("open provider configuration: %w", err)
				}
				_ = json.Unmarshal(plain, &config)
			}
			if in.Provider.ClearCredentials {
				config = map[string]string{}
			}
			for key, value := range in.Provider.Config {
				key = strings.TrimSpace(key)
				value = strings.TrimSpace(value)
				if key == "" || len(key) > 80 {
					continue
				}
				if value == "" && notificationSecretKey(key) && !in.Provider.ClearCredentials {
					continue
				}
				config[key] = value
			}
			fromName := strings.TrimSpace(in.Provider.FromName)
			fromEmail := strings.TrimSpace(in.Provider.FromEmail)
			replyTo := strings.TrimSpace(in.Provider.ReplyTo)
			if exists && in.Provider.FromName == "" && in.Provider.FromEmail == "" && in.Provider.ReplyTo == "" {
				fromName, fromEmail, replyTo = existingFromName, existingFromEmail, existingReplyTo
			}
			if replyTo != "" {
				if _, err := mail.ParseAddress(replyTo); err != nil {
					return invalid("provider.reply_to", "INVALID", "Reply-to email is invalid.")
				}
			}
			if provider == "smtp" || provider == "mailjet" {
				if fromEmail != "" {
					if _, err := mail.ParseAddress(fromEmail); err != nil {
						return invalid("provider.from_email", "INVALID", "Sender email is invalid.")
					}
				}
				if enabled && (fromEmail == "" || !providerConfigComplete(provider, config)) {
					return invalid("provider.config", "INCOMPLETE", "Provider credentials and sender email are required before enabling.")
				}
			} else if enabled && !providerConfigComplete(provider, config) {
				return invalid("provider.config", "INCOMPLETE", "Provider credentials are required before enabling.")
			}
			plain, _ := json.Marshal(config)
			sealed, err := a.sealer.Seal(plain)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO notification_provider_configs
					(provider, enabled, config_sealed, from_name, from_email, reply_to, updated_by, updated_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,now())
				ON CONFLICT (provider) DO UPDATE SET enabled=EXCLUDED.enabled, config_sealed=EXCLUDED.config_sealed,
					from_name=EXCLUDED.from_name, from_email=EXCLUDED.from_email, reply_to=EXCLUDED.reply_to,
					updated_by=EXCLUDED.updated_by, updated_at=now()`,
				provider, enabled, []byte(sealed), fromName, fromEmail, replyTo, p.User.ID); err != nil {
				return err
			}
			configKeys := make([]string, 0, len(config))
			for key, value := range config {
				if value != "" {
					configKeys = append(configKeys, key)
				}
			}
			sort.Strings(configKeys)
			auditEntries = append(auditEntries, struct {
				action, entityType, entityID string
				before, after                any
			}{"notification.provider_updated", "notification_provider", provider,
				map[string]any{"provider": provider, "enabled": existingEnabled, "from_email": existingFromEmail},
				map[string]any{"provider": provider, "enabled": enabled, "from_name": fromName,
					"from_email": fromEmail, "reply_to": replyTo, "config_keys": configKeys}})
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for _, entry := range auditEntries {
		a.recordNotificationAudit(r, p, entry.action, entry.entityType, entry.entityID, entry.before, entry.after)
	}
	writeData(w, http.StatusOK, map[string]any{"status": "saved"}, nil)
}

func validHexColor(value string) bool {
	if len(value) != 7 || value[0] != '#' {
		return false
	}
	_, err := strconv.ParseUint(value[1:], 16, 32)
	return err == nil
}

func validHttpURL(value string) bool {
	return strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "http://")
}

func notificationSecretKey(key string) bool {
	switch strings.ToLower(key) {
	case "pass", "password", "api_secret", "api_key", "token", "secret", "access_token":
		return true
	}
	return false
}

func providerConfigComplete(provider string, config map[string]string) bool {
	get := func(key string) string { return strings.TrimSpace(config[key]) }
	switch provider {
	case "smtp":
		return get("host") != "" && get("port") != ""
	case "mailjet":
		return get("api_key") != "" && get("api_secret") != ""
	case "webhook":
		return get("url") != ""
	case "whatsapp":
		return (get("phone_number_id") != "" && get("access_token") != "") || get("url") != ""
	}
	return false
}

func (a *API) handlePlatformTestNotificationProvider(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var in struct {
		To string `json:"to"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	to := strings.TrimSpace(in.To)
	if parsed, err := mail.ParseAddress(to); err != nil || parsed.Address == "" {
		a.fail(w, r, invalid("to", "INVALID", "Enter a valid recipient email address."))
		return
	}
	tpl := notifications.Template{
		Key: "provider_test", Name: "Provider test", Subject: "{{notification_title}}", HTMLBody: "<p>{{notification_body}}</p>",
		TextBody: "{{notification_title}}\n\n{{notification_body}}", IsActive: true,
	}
	data := notifications.SampleTemplateData()
	data["notification_title"] = "Sewio email delivery test"
	data["notification_body"] = "Your notification provider configuration is working. This is a test message from Super Admin Notification Management."
	subject, htmlBody, textBody, err := notifications.RenderNotification(tpl, data, a.notificationBranding(r.Context(), ""), time.Now().UTC())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.sendNotificationTestEmail(w, r, p, to, subject, htmlBody, textBody, "notification.provider_tested", "notification_provider", "email")
}

// ---------------------------------------------------------------------------
// Super Admin: delivery monitoring, organizations, analytics, audit and suppressions
// ---------------------------------------------------------------------------

func (a *API) handlePlatformNotificationDeliveries(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	limit := notificationLimit(r, 100, 200)
	rows, err := a.listNotificationDeliveries(r.Context(), strings.TrimSpace(r.URL.Query().Get("tenant_id")),
		strings.TrimSpace(r.URL.Query().Get("status")), strings.TrimSpace(r.URL.Query().Get("channel")),
		strings.TrimSpace(r.URL.Query().Get("event_key")), limit)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handlePlatformRetryNotificationDelivery(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	source, ok, err := a.retryNotificationDelivery(r.Context(), id, "")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !ok {
		a.fail(w, r, errNotFound)
		return
	}
	a.recordNotificationAudit(r, p, "notification.delivery_retried", "notification_"+source, id, nil, map[string]any{"source": source, "status": "queued"})
	writeData(w, http.StatusOK, map[string]any{"id": id, "source": source, "status": "queued"}, nil)
}

func (a *API) handlePlatformNotificationOrganizations(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT t.id::text AS id, t.display_name, t.slug::text AS slug, t.status,
		       (SELECT count(*) FROM organization_notification_settings s WHERE s.tenant_id=t.id) AS configured_events,
		       (SELECT count(*) FROM organization_customer_notifications c WHERE c.tenant_id=t.id AND c.enabled IS NOT NULL) AS customer_overrides,
		       (SELECT count(*) FROM notification_recipient_users ru WHERE ru.tenant_id=t.id) AS individual_recipients,
		       (SELECT count(*) FROM notifications n WHERE n.tenant_id=t.id) AS notifications_total,
		       (SELECT count(*) FROM notification_queue q WHERE q.tenant_id=t.id AND q.status IN ('queued','processing','dead_letter')) AS pending_or_failed_deliveries,
		       (SELECT max(n.created_at) FROM notifications n WHERE n.tenant_id=t.id) AS last_notification_at
		FROM tenants t ORDER BY t.display_name LIMIT 300`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handlePlatformNotificationOrganizationDetail(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	tenantID := r.PathValue("tenantID")
	if _, err := uuid.Parse(tenantID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenant, err := queryOneMap(r.Context(), a.pool, `
		SELECT id::text AS id, display_name, legal_name, slug::text AS slug, status, timezone, created_at
		FROM tenants WHERE id=$1`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	settings, _ := queryMaps(r.Context(), a.pool, `
		SELECT s.event_key, e.name AS event_name, s.enabled, s.channels, s.template_key, s.recipients_customized, s.updated_at
		FROM organization_notification_settings s JOIN notification_events e ON e.key=s.event_key
		WHERE s.tenant_id=$1 ORDER BY e.sort_order, e.key`, tenantID)
	rules, _ := queryMaps(r.Context(), a.pool, `
		SELECT event_key, role_code, created_at FROM notification_recipient_rules WHERE tenant_id=$1 ORDER BY event_key, role_code`, tenantID)
	users, _ := queryMaps(r.Context(), a.pool, `
		SELECT ru.event_key, ru.user_id::text AS user_id, u.display_name, u.email::text AS email, ru.created_at
		FROM notification_recipient_users ru JOIN users u ON u.id=ru.user_id
		WHERE ru.tenant_id=$1 ORDER BY ru.event_key, u.display_name`, tenantID)
	customer, _ := queryMaps(r.Context(), a.pool, `
		SELECT c.event_key, e.name AS event_name, c.enabled, c.updated_at
		FROM organization_customer_notifications c JOIN notification_events e ON e.key=c.event_key
		WHERE c.tenant_id=$1 ORDER BY e.sort_order, e.key`, tenantID)
	deliveries, _ := a.listNotificationDeliveries(r.Context(), tenantID, "", "", "", 50)
	audit, _ := a.listNotificationAudit(r.Context(), tenantID, 50)
	writeData(w, http.StatusOK, map[string]any{
		"tenant": tenant, "settings": settings, "recipient_rules": rules, "recipient_users": users,
		"customer_settings": customer, "deliveries": deliveries, "audit": audit,
	}, nil)
}

func (a *API) handlePlatformNotificationAnalytics(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	ctx := r.Context()
	queueStatus, _ := queryMaps(ctx, a.pool, `
		SELECT status, count(*) AS count FROM notification_queue GROUP BY status ORDER BY status`)
	deliveryStatus, _ := queryMaps(ctx, a.pool, `
		SELECT status, count(*) AS count FROM notification_deliveries GROUP BY status ORDER BY status`)
	queueChannel, _ := queryMaps(ctx, a.pool, `
		SELECT channel, count(*) AS count FROM notification_queue GROUP BY channel ORDER BY channel`)
	topEvents, _ := queryMaps(ctx, a.pool, `
		SELECT event_key, count(*) AS count, max(created_at) AS last_seen
		FROM notifications WHERE created_at >= now()-interval '30 days'
		GROUP BY event_key ORDER BY count DESC, event_key LIMIT 12`)
	daily, _ := queryMaps(ctx, a.pool, `
		SELECT to_char(date_trunc('day', created_at), 'YYYY-MM-DD') AS day, count(*) AS count
		FROM notifications WHERE created_at >= now()-interval '14 days'
		GROUP BY date_trunc('day', created_at) ORDER BY day`)
	topOrganizations, _ := queryMaps(ctx, a.pool, `
		SELECT t.id::text AS tenant_id, t.display_name, count(n.id) AS notifications,
		       count(*) FILTER (WHERE n.read_at IS NULL) AS unread
		FROM tenants t JOIN notifications n ON n.tenant_id=t.id AND n.created_at >= now()-interval '30 days'
		GROUP BY t.id, t.display_name ORDER BY notifications DESC LIMIT 10`)
	failuresByChannel, _ := queryMaps(ctx, a.pool, `
		SELECT channel, count(*) AS count FROM notification_queue
		WHERE status IN ('failed','dead_letter') GROUP BY channel ORDER BY channel`)
	writeData(w, http.StatusOK, map[string]any{
		"queue_by_status": queueStatus, "deliveries_by_status": deliveryStatus, "queue_by_channel": queueChannel,
		"failures_by_channel": failuresByChannel, "top_events": topEvents, "daily_notifications": daily,
		"top_organizations": topOrganizations,
	}, nil)
}

func (a *API) handlePlatformNotificationAudit(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := a.listNotificationAudit(r.Context(), strings.TrimSpace(r.URL.Query().Get("tenant_id")), notificationLimit(r, 150, 300))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handlePlatformNotificationSuppressions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT s.id::text AS id, s.tenant_id::text AS tenant_id, t.display_name AS tenant_name,
		       s.email::text AS email, s.reason, s.notes, s.created_at
		FROM notification_suppressions s LEFT JOIN tenants t ON t.id=s.tenant_id
		ORDER BY s.created_at DESC LIMIT 300`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handlePlatformCreateNotificationSuppression(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var in struct {
		Email    string `json:"email"`
		Reason   string `json:"reason"`
		Notes    string `json:"notes"`
		TenantID string `json:"tenant_id"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if parsed, err := mail.ParseAddress(in.Email); err != nil || parsed.Address != in.Email {
		a.fail(w, r, invalid("email", "INVALID", "Enter a valid email address."))
		return
	}
	if in.Reason == "" {
		in.Reason = "manual"
	}
	switch in.Reason {
	case "unsubscribe", "bounce", "complaint", "manual":
	default:
		a.fail(w, r, invalid("reason", "INVALID", "Reason must be unsubscribe, bounce, complaint or manual."))
		return
	}
	var tenantID *string
	if value := strings.TrimSpace(in.TenantID); value != "" {
		if _, err := uuid.Parse(value); err != nil {
			a.fail(w, r, invalid("tenant_id", "INVALID", "Organization is invalid."))
			return
		}
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM tenants WHERE id=$1)`, value).Scan(&exists); err != nil || !exists {
			a.fail(w, r, invalid("tenant_id", "NOT_FOUND", "Organization was not found."))
			return
		}
		tenantID = &value
	}
	var id string
	err := a.pool.QueryRow(r.Context(), `
		INSERT INTO notification_suppressions (tenant_id, email, reason, notes, created_by)
		VALUES ($1,$2,$3,NULLIF($4,''),$5)
		ON CONFLICT (tenant_id, email) DO UPDATE SET reason=EXCLUDED.reason, notes=EXCLUDED.notes
		RETURNING id`, tenantID, in.Email, in.Reason, strings.TrimSpace(in.Notes), p.User.ID).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.recordNotificationAudit(r, p, "notification.suppression_added", "notification_suppression", id, nil,
		map[string]any{"email": in.Email, "reason": in.Reason, "tenant_id": tenantID})
	writeData(w, http.StatusCreated, map[string]any{"id": id, "email": in.Email, "reason": in.Reason, "tenant_id": tenantID}, nil)
}

func (a *API) handlePlatformDeleteNotificationSuppression(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var email string
	if err := a.pool.QueryRow(r.Context(), `DELETE FROM notification_suppressions WHERE id=$1 RETURNING email::text`, id).Scan(&email); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	a.recordNotificationAudit(r, p, "notification.suppression_removed", "notification_suppression", id,
		map[string]any{"email": email}, nil)
	w.WriteHeader(http.StatusNoContent)
}
