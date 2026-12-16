package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sewio/sewio/internal/identity"
)

type notification struct {
	ID         string     `json:"id"`
	EventKey   string     `json:"event_key"`
	EntityType *string    `json:"entity_type,omitempty"`
	EntityID   *string    `json:"entity_id,omitempty"`
	Title      string     `json:"title"`
	Body       string     `json:"body"`
	Priority   string     `json:"priority"`
	Category   *string    `json:"category,omitempty"`
	Link       *string    `json:"link,omitempty"`
	ReadAt     *time.Time `json:"read_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

func (a *API) handleListNotifications(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "notifications.view") {
		return
	}
	unread := r.URL.Query().Get("unread") == "true"
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 200 {
		limit = 50
	}
	offset := (page - 1) * limit
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, event_key, entity_type, entity_id, title, body, priority, category, link, read_at, created_at
		FROM notifications
		WHERE tenant_id=$1 AND recipient_user_id=$2 AND delivered_in_app=TRUE
		  AND (NOT $3 OR read_at IS NULL)
		  AND ($4 = '' OR category = $4)
		ORDER BY created_at DESC
		LIMIT $5 OFFSET $6`,
		p.ActiveTenant.ID, p.User.ID, unread, category, limit, offset)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []notification{}
	for rows.Next() {
		var n notification
		if err := rows.Scan(&n.ID, &n.EventKey, &n.EntityType, &n.EntityID, &n.Title, &n.Body,
			&n.Priority, &n.Category, &n.Link, &n.ReadAt, &n.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	var unreadCount, total int
	_ = a.pool.QueryRow(r.Context(), `
		SELECT count(*) FILTER (WHERE read_at IS NULL), count(*)
		FROM notifications
		WHERE tenant_id=$1 AND recipient_user_id=$2 AND delivered_in_app=TRUE
		  AND ($3 = '' OR category = $3)`,
		p.ActiveTenant.ID, p.User.ID, category).Scan(&unreadCount, &total)
	writeData(w, http.StatusOK, out, map[string]any{
		"unread_count": unreadCount, "total": total, "page": page, "limit": limit,
		"has_more": offset+len(out) < total,
	})
}

func (a *API) handleMarkNotificationRead(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "notifications.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE notifications SET read_at=now()
		WHERE tenant_id=$1 AND recipient_user_id=$2 AND id=$3 AND delivered_in_app=TRUE AND read_at IS NULL`,
		p.ActiveTenant.ID, p.User.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		// Marking an already-read notification is idempotent for the owner.
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM notifications
			WHERE tenant_id=$1 AND recipient_user_id=$2 AND id=$3 AND delivered_in_app=TRUE)`,
			p.ActiveTenant.ID, p.User.ID, id).Scan(&exists); err != nil || !exists {
			a.fail(w, r, errNotFound)
			return
		}
	}
	writeData(w, http.StatusOK, map[string]any{"status": "read"}, nil)
}

func (a *API) handleMarkAllNotificationsRead(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "notifications.view") {
		return
	}
	_, err := a.pool.Exec(r.Context(), `
		UPDATE notifications SET read_at=now()
		WHERE tenant_id=$1 AND recipient_user_id=$2 AND delivered_in_app=TRUE AND read_at IS NULL`,
		p.ActiveTenant.ID, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"status": "read"}, nil)
}

type notificationPreference struct {
	EventGroup string `json:"event_group"`
	InApp      bool   `json:"in_app"`
	Email      bool   `json:"email"`
	Digest     bool   `json:"digest"`
}

var defaultNotificationGroups = []string{
	"order", "invoice", "payment", "inventory", "production", "quality",
	"machine", "dispatch", "expense", "customer", "tenant",
}

func (a *API) handleListNotificationPreferences(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "notifications.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT event_group, in_app, email, digest FROM notification_preferences
		WHERE tenant_id=$1 AND user_id=$2 ORDER BY event_group`, p.ActiveTenant.ID, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	saved := map[string]notificationPreference{}
	for rows.Next() {
		var pref notificationPreference
		if err := rows.Scan(&pref.EventGroup, &pref.InApp, &pref.Email, &pref.Digest); err != nil {
			a.fail(w, r, err)
			return
		}
		saved[pref.EventGroup] = pref
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]notificationPreference, 0, len(defaultNotificationGroups)+len(saved))
	seen := map[string]bool{}
	for _, group := range defaultNotificationGroups {
		pref, ok := saved[group]
		if !ok {
			pref = notificationPreference{EventGroup: group, InApp: true, Email: false, Digest: false}
		}
		out = append(out, pref)
		seen[group] = true
	}
	for group, pref := range saved {
		if !seen[group] {
			out = append(out, pref)
		}
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleSetNotificationPreference(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "notifications.edit") {
		return
	}
	var req notificationPreference
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.EventGroup = strings.TrimSpace(req.EventGroup)
	if req.EventGroup == "" || len(req.EventGroup) > 60 {
		a.fail(w, r, invalid("event_group", "REQUIRED", "Event group is required."))
		return
	}
	_, err := a.pool.Exec(r.Context(), `
		INSERT INTO notification_preferences (tenant_id, user_id, event_group, in_app, email, digest)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (tenant_id, user_id, event_group)
		DO UPDATE SET in_app=EXCLUDED.in_app, email=EXCLUDED.email, digest=EXCLUDED.digest, updated_at=now()`,
		p.ActiveTenant.ID, p.User.ID, req.EventGroup, req.InApp, req.Email, req.Digest)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, req, nil)
}

type notificationRule struct {
	ID       string   `json:"id"`
	EventKey string   `json:"event_key"`
	Enabled  bool     `json:"enabled"`
	Channels []string `json:"channels"`
	Priority string   `json:"priority"`
}

func (a *API) handleListNotificationRules(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.notifications") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, event_key, enabled, channels, priority FROM notification_rules
		WHERE tenant_id=$1 ORDER BY event_key`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []notificationRule{}
	for rows.Next() {
		var rule notificationRule
		var channels []byte
		if err := rows.Scan(&rule.ID, &rule.EventKey, &rule.Enabled, &channels, &rule.Priority); err != nil {
			a.fail(w, r, err)
			return
		}
		_ = json.Unmarshal(channels, &rule.Channels)
		out = append(out, rule)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleSetNotificationRule(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.notifications") {
		return
	}
	var req notificationRule
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.EventKey = strings.TrimSpace(req.EventKey)
	if req.EventKey == "" || len(req.EventKey) > 120 {
		a.fail(w, r, invalid("event_key", "REQUIRED", "Event key is required."))
		return
	}
	if req.Priority == "" {
		req.Priority = "normal"
	}
	if req.Channels == nil {
		req.Channels = []string{"in_app"}
	}
	// Mandatory/globally-disabled events cannot be overridden via the legacy
	// rule endpoint either.
	def, err := notificationsLoadEvent(r, a, req.EventKey)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !def.Enabled {
		a.fail(w, r, invalid("event_key", "GLOBAL_DISABLED", "This notification event is disabled globally."))
		return
	}
	if def.Mandatory && !req.Enabled {
		a.fail(w, r, invalid("enabled", "MANDATORY", "This notification is mandatory and cannot be disabled."))
		return
	}
	if !def.OrgCustomizable && def.Registered {
		a.fail(w, r, invalid("event_key", "LOCKED", "This notification is controlled by the global policy."))
		return
	}
	channels, _ := json.Marshal(req.Channels)
	var oldJSON []byte
	oldEnabled := true
	var oldChannels []byte
	_ = a.pool.QueryRow(r.Context(), `SELECT enabled, channels FROM notification_rules WHERE tenant_id=$1 AND event_key=$2`,
		p.ActiveTenant.ID, req.EventKey).Scan(&oldEnabled, &oldChannels)
	oldJSON, _ = json.Marshal(map[string]any{"enabled": oldEnabled, "channels": json.RawMessage(oldChannels), "priority": req.Priority})
	_, err = a.pool.Exec(r.Context(), `
		INSERT INTO notification_rules (tenant_id, event_key, enabled, channels, priority)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (tenant_id, event_key)
		DO UPDATE SET enabled=EXCLUDED.enabled, channels=EXCLUDED.channels,
		              priority=EXCLUDED.priority, updated_at=now()`,
		p.ActiveTenant.ID, req.EventKey, req.Enabled, channels, req.Priority)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.recordNotificationAudit(r, p, "notification.rule_updated", "notification_rule", req.EventKey, oldJSON,
		map[string]any{"enabled": req.Enabled, "channels": req.Channels, "priority": req.Priority})
	writeData(w, http.StatusOK, req, nil)
}

func (a *API) handleListNotificationDeliveries(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.notifications") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, notification_id, channel, destination_ref, provider, status, attempts,
		       next_attempt_at, sent_at, error_code, created_at
		FROM notification_deliveries WHERE tenant_id=$1
		ORDER BY created_at DESC LIMIT 100`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, notificationID, channel, destination, provider, status string
		var attempts int
		var next time.Time
		var sent *time.Time
		var errorCode *string
		var created time.Time
		if err := rows.Scan(&id, &notificationID, &channel, &destination, &provider, &status, &attempts,
			&next, &sent, &errorCode, &created); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "notification_id": notificationID, "channel": channel,
			"destination": destination, "provider": provider, "status": status, "attempts": attempts,
			"next_attempt_at": next, "sent_at": sent, "error_code": errorCode, "created_at": created})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleRetryNotificationDelivery(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.notifications") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE notification_deliveries
		SET status='queued', next_attempt_at=now(), attempts=0, error_code=NULL, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 AND status IN ('failed','queued')`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	a.recordNotificationAudit(r, p, "notification.delivery_retried", "notification_delivery", id, nil, map[string]any{"status": "queued"})
	writeData(w, http.StatusOK, map[string]string{"status": "queued"}, nil)
}
