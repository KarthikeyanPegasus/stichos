package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"

	"github.com/jackc/pgx/v5"
)

func (a *API) handlePlatformTenants(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !p.PlatformAdmin {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "Platform administrator access is required.")
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT t.id, t.slug, t.display_name, t.status, t.default_currency, t.created_at,
		       COALESCE((SELECT u.email::text FROM tenant_memberships tm
		           JOIN users u ON u.id=tm.user_id
		           JOIN membership_roles mr ON mr.membership_id=tm.id
		           JOIN roles ro ON ro.id=mr.role_id
		           WHERE tm.tenant_id=t.id AND tm.status='active' AND ro.code='owner'
		           ORDER BY tm.joined_at LIMIT 1),''),
		       COALESCE((SELECT pl.name FROM subscriptions s JOIN plans pl ON pl.id=s.plan_id
		           WHERE s.tenant_id=t.id ORDER BY s.created_at DESC LIMIT 1),'—'),
		       COALESCE((SELECT s.status FROM subscriptions s
		           WHERE s.tenant_id=t.id ORDER BY s.created_at DESC LIMIT 1),'—'),
		       (SELECT count(*) FROM tenant_memberships tm WHERE tm.tenant_id=t.id AND tm.status='active'),
		       (SELECT count(*) FROM sales_orders o WHERE o.tenant_id=t.id)
		FROM tenants t ORDER BY t.created_at DESC`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, slug, name, status, currency, owner, plan, subStatus string
		var created interface{}
		var users, orders int
		if err := rows.Scan(&id, &slug, &name, &status, &currency, &created, &owner, &plan, &subStatus, &users, &orders); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "slug": slug, "name": name, "status": status,
			"currency": currency, "created_at": created, "owner_email": owner, "plan": plan,
			"subscription_status": subStatus, "users": users, "orders": orders})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handlePlatformUpdateTenant(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !p.PlatformAdmin {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "Platform administrator access is required.")
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Status = strings.TrimSpace(req.Status)
	switch req.Status {
	case "pending_setup", "trial", "active", "past_due", "suspended", "closed":
	default:
		a.fail(w, r, invalid("status", "INVALID", "Tenant status is not supported."))
		return
	}
	var before string
	if err := a.pool.QueryRow(r.Context(), `SELECT status FROM tenants WHERE id=$1`, id).Scan(&before); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE tenants SET status=$2 WHERE id=$1`, id, req.Status); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'tenant.status_changed','tenant',$1,$2)`,
			id, map[string]any{"from": before, "to": req.Status, "reason": req.Reason}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &id, ActorUserID: &p.User.ID, Action: "platform.tenant_status_changed",
			EntityType: "tenant", EntityID: &id, Before: map[string]any{"status": before},
			After: map[string]any{"status": req.Status}, Reason: req.Reason,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"id": id, "status": req.Status}, nil)
}

func (a *API) handlePlatformTenantDetail(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !p.PlatformAdmin {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "Platform administrator access is required.")
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var slug, name, status, currency string
	var created interface{}
	if err := a.pool.QueryRow(r.Context(), `
		SELECT slug, display_name, status, default_currency, created_at FROM tenants WHERE id=$1`, id).
		Scan(&slug, &name, &status, &currency, &created); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	detail := map[string]any{"id": id, "slug": slug, "name": name, "status": status,
		"currency": currency, "created_at": created}

	var subID, planCode, planName, subStatus string
	var trialEnd, periodEnd *time.Time
	var cancelAtEnd bool
	err := a.pool.QueryRow(r.Context(), `
		SELECT s.id, pl.code, pl.name, s.status, s.trial_end, s.period_end, s.cancel_at_period_end
		FROM subscriptions s JOIN plans pl ON pl.id=s.plan_id
		WHERE s.tenant_id=$1 ORDER BY s.created_at DESC LIMIT 1`, id).
		Scan(&subID, &planCode, &planName, &subStatus, &trialEnd, &periodEnd, &cancelAtEnd)
	if err == nil {
		detail["subscription"] = map[string]any{"id": subID, "plan_code": planCode, "plan_name": planName,
			"status": subStatus, "trial_end": trialEnd, "period_end": periodEnd, "cancel_at_period_end": cancelAtEnd}
	}
	var users, locations, customers, orders, invoices int64
	_ = a.pool.QueryRow(r.Context(), `
		SELECT (SELECT count(*) FROM tenant_memberships WHERE tenant_id=$1 AND status='active'),
		       (SELECT count(*) FROM tenant_locations WHERE tenant_id=$1),
		       (SELECT count(*) FROM customers WHERE tenant_id=$1),
		       (SELECT count(*) FROM sales_orders WHERE tenant_id=$1),
		       (SELECT count(*) FROM sales_invoices WHERE tenant_id=$1)`, id).
		Scan(&users, &locations, &customers, &orders, &invoices)
	detail["usage"] = map[string]any{"users": users, "locations": locations,
		"customers": customers, "orders": orders, "invoices": invoices}

	var owner *string
	_ = a.pool.QueryRow(r.Context(), `
		SELECT u.email::text FROM tenant_memberships tm
		JOIN users u ON u.id=tm.user_id
		JOIN membership_roles mr ON mr.membership_id=tm.id
		JOIN roles ro ON ro.id=mr.role_id
		WHERE tm.tenant_id=$1 AND tm.status='active' AND ro.code='owner'
		ORDER BY tm.joined_at LIMIT 1`, id).Scan(&owner)
	detail["owner_email"] = owner

	events := []map[string]any{}
	if subID != "" {
		rows, err := a.pool.Query(r.Context(), `
			SELECT event_type, payload, occurred_at FROM subscription_events
			WHERE tenant_id=$1 ORDER BY occurred_at DESC LIMIT 20`, id)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var eventType string
			var payload []byte
			var occurred time.Time
			if err := rows.Scan(&eventType, &payload, &occurred); err != nil {
				a.fail(w, r, err)
				return
			}
			events = append(events, map[string]any{"event_type": eventType, "payload": json.RawMessage(payload), "occurred_at": occurred})
		}
	}
	detail["subscription_events"] = events

	auditRows, err := a.pool.Query(r.Context(), `
		SELECT action, entity_type, entity_id, reason, created_at FROM audit_logs
		WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 20`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer auditRows.Close()
	auditEvents := []map[string]any{}
	for auditRows.Next() {
		var action, entityType string
		var entityID *string
		var reason *string
		var createdAt time.Time
		if err := auditRows.Scan(&action, &entityType, &entityID, &reason, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		auditEvents = append(auditEvents, map[string]any{"action": action, "entity_type": entityType,
			"entity_id": entityID, "reason": reason, "created_at": createdAt})
	}
	detail["recent_audit"] = auditEvents
	writeData(w, http.StatusOK, detail, nil)
}
