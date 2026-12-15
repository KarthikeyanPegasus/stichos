package httpapi

import (
	"encoding/json"
	"net/http"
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
	ReadAt     *time.Time `json:"read_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

func (a *API) handleListNotifications(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "notifications.view") {
		return
	}
	unread := r.URL.Query().Get("unread") == "true"
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, event_key, entity_type, entity_id, title, body, priority, read_at, created_at
		FROM notifications
		WHERE tenant_id=$1 AND recipient_user_id=$2 AND (NOT $3 OR read_at IS NULL)
		ORDER BY created_at DESC LIMIT 100`, p.ActiveTenant.ID, p.User.ID, unread)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []notification{}
	for rows.Next() {
		var n notification
		if err := rows.Scan(&n.ID, &n.EventKey, &n.EntityType, &n.EntityID, &n.Title, &n.Body,
			&n.Priority, &n.ReadAt, &n.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, n)
	}
	var unreadCount int
	_ = a.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM notifications
		WHERE tenant_id=$1 AND recipient_user_id=$2 AND read_at IS NULL`,
		p.ActiveTenant.ID, p.User.ID).Scan(&unreadCount)
	writeData(w, http.StatusOK, out, map[string]any{"unread_count": unreadCount})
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
		WHERE tenant_id=$1 AND recipient_user_id=$2 AND id=$3 AND read_at IS NULL`,
		p.ActiveTenant.ID, p.User.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"status": "read"}, nil)
}

func (a *API) handleMarkAllNotificationsRead(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "notifications.view") {
		return
	}
	_, err := a.pool.Exec(r.Context(), `
		UPDATE notifications SET read_at=now()
		WHERE tenant_id=$1 AND recipient_user_id=$2 AND read_at IS NULL`,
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
	// Return the effective preference set, filling sensible defaults (in-app
	// enabled, email/digest off) for event groups the user has not customised.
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
	if req.EventGroup == "" {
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
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "notifications.edit") {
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
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "notifications.edit") {
		return
	}
	var req notificationRule
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if strings.TrimSpace(req.EventKey) == "" {
		a.fail(w, r, invalid("event_key", "REQUIRED", "Event key is required."))
		return
	}
	if req.Priority == "" {
		req.Priority = "normal"
	}
	if req.Channels == nil {
		req.Channels = []string{"in_app"}
	}
	channels, _ := json.Marshal(req.Channels)
	_, err := a.pool.Exec(r.Context(), `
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
	writeData(w, http.StatusOK, req, nil)
}

func (a *API) handleListNotificationDeliveries(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "notifications.edit") {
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
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "notifications.edit") {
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
	writeData(w, http.StatusOK, map[string]string{"status": "queued"}, nil)
}
