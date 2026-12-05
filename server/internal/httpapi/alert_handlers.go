package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListAlertRules(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT key, name, description, event_action, threshold, window_minutes, severity, enabled
		FROM alert_rules ORDER BY key`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var key, name, description, action, severity string
		var threshold, window int
		var enabled bool
		if err := rows.Scan(&key, &name, &description, &action, &threshold, &window, &severity, &enabled); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"key": key, "name": name, "description": description,
			"event_action": action, "threshold": threshold, "window_minutes": window,
			"severity": severity, "enabled": enabled})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleListAlerts(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT e.id, e.rule_key, r.name, e.severity, e.title, e.body, e.status,
		       e.payload, e.acknowledged_at, e.resolved_at, e.created_at,
		       COALESCE(e.tenant_id::text,''), COALESCE(t.display_name,'')
		FROM alert_events e
		JOIN alert_rules r ON r.key=e.rule_key
		LEFT JOIN tenants t ON t.id=e.tenant_id
		WHERE ($1='' OR e.status=$1)
		ORDER BY e.created_at DESC LIMIT 200`, status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, ruleKey, ruleName, severity, title, body, state string
		var payload []byte
		var acknowledgedAt, resolvedAt *time.Time
		var createdAt time.Time
		var tenantID, tenantName string
		if err := rows.Scan(&id, &ruleKey, &ruleName, &severity, &title, &body, &state, &payload,
			&acknowledgedAt, &resolvedAt, &createdAt, &tenantID, &tenantName); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "rule_key": ruleKey, "rule_name": ruleName,
			"severity": severity, "title": title, "body": body, "status": state, "payload": payload,
			"acknowledged_at": acknowledgedAt, "resolved_at": resolvedAt, "created_at": createdAt,
			"tenant_id": tenantID, "tenant_name": tenantName})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleUpdateAlert(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Status != "acknowledged" && req.Status != "resolved" && req.Status != "open" {
		a.fail(w, r, invalid("status", "INVALID", "Status must be open, acknowledged or resolved."))
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE alert_events
		SET status=$2::text,
		    acknowledged_by=CASE WHEN $2::text='acknowledged' THEN $3 ELSE acknowledged_by END,
		    acknowledged_at=CASE WHEN $2::text='acknowledged' THEN now() ELSE acknowledged_at END,
		    resolved_at=CASE WHEN $2::text='resolved' THEN now() ELSE NULL END
		WHERE id=$1`, id, req.Status, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": req.Status}, nil)
}

// handleSecurityEvents exposes a pollable, platform-admin-only audit stream for
// an external SIEM or log pipeline.
func (a *API) handleSecurityEvents(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	since := time.Now().Add(-24 * time.Hour)
	if raw := strings.TrimSpace(r.URL.Query().Get("since")); raw != "" {
		if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
			since = parsed
		} else if parsed, err := parseDate(raw, "since"); err == nil {
			since = parsed
		} else {
			a.fail(w, r, invalid("since", "INVALID", "Since must be RFC3339 or a date."))
			return
		}
	}
	limit := 500
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, err := parseLimit(raw, 500); err == nil {
			limit = parsed
		}
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.tenant_id, t.display_name, l.actor_user_id, l.action, l.entity_type,
		       l.entity_id, l.reason, l.correlation_id, l.ip_hash, l.metadata, l.created_at
		FROM audit_logs l
		LEFT JOIN tenants t ON t.id=l.tenant_id
		WHERE l.created_at >= $1
		  AND (l.action LIKE 'auth.%' OR l.action LIKE 'platform.impersonation.%'
		       OR l.action LIKE 'privacy.%' OR l.action LIKE 'data.exported'
		       OR l.action LIKE 'gst.document.%' OR l.action LIKE 'alert.%'
		       OR l.action LIKE 'compliance.dpa.%')
		ORDER BY l.created_at DESC LIMIT $2`, since, limit)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, action, entityType string
		var tenantID, tenantName, actorID, entityID, reason, correlationID, ipHash *string
		var metadata []byte
		var createdAt time.Time
		if err := rows.Scan(&id, &tenantID, &tenantName, &actorID, &action, &entityType,
			&entityID, &reason, &correlationID, &ipHash, &metadata, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "tenant_id": tenantID, "tenant_name": tenantName,
			"actor_user_id": actorID, "action": action, "entity_type": entityType,
			"entity_id": entityID, "reason": reason, "correlation_id": correlationID,
			"ip_hash": ipHash, "metadata": metadata, "created_at": createdAt})
	}
	writeData(w, http.StatusOK, out, nil)
}
