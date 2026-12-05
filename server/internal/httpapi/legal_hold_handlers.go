package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListLegalHolds(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "privacy.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT h.id, h.name, h.scope, COALESCE(h.entity_id::text,''), h.reason, h.matter_ref,
		       h.status, COALESCE(u.display_name,''), h.placed_at, COALESCE(v.display_name,''),
		       h.released_at, COALESCE(h.release_notes,'')
		FROM legal_holds h
		LEFT JOIN users u ON u.id=h.placed_by
		LEFT JOIN users v ON v.id=h.released_by
		WHERE h.tenant_id=$1 ORDER BY h.status, h.placed_at DESC`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, scope, entityID, reason, matter, status, placedBy, releasedBy, releaseNotes string
		var placedAt time.Time
		var releasedAt *time.Time
		if err := rows.Scan(&id, &name, &scope, &entityID, &reason, &matter, &status, &placedBy,
			&placedAt, &releasedBy, &releasedAt, &releaseNotes); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "name": name, "scope": scope,
			"entity_id": entityID, "reason": reason, "matter_ref": matter, "status": status,
			"placed_by": placedBy, "placed_at": placedAt, "released_by": releasedBy,
			"released_at": releasedAt, "release_notes": releaseNotes})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateLegalHold(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "privacy.manage") {
		return
	}
	var req struct {
		Name      string `json:"name"`
		Scope     string `json:"scope"`
		EntityID  string `json:"entity_id"`
		Reason    string `json:"reason"`
		MatterRef string `json:"matter_ref"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Name == "" || len(req.Name) > 160 || len(req.Reason) < 5 {
		a.fail(w, r, invalid("name", "REQUIRED", "Hold name and reason are required."))
		return
	}
	switch req.Scope {
	case "tenant", "audit", "sessions", "notifications", "documents", "customer", "worker":
	default:
		a.fail(w, r, invalid("scope", "INVALID", "Hold scope is not supported."))
		return
	}
	if (req.Scope == "customer" || req.Scope == "worker") && req.EntityID == "" {
		a.fail(w, r, invalid("entity_id", "REQUIRED", "Customer and worker holds need an entity id."))
		return
	}
	if req.EntityID != "" {
		if _, err := uuid.Parse(req.EntityID); err != nil {
			a.fail(w, r, invalid("entity_id", "INVALID", "Entity id is invalid."))
			return
		}
	}
	tenantID := p.ActiveTenant.ID
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO legal_holds (tenant_id, name, scope, entity_id, reason, matter_ref, placed_by)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7) RETURNING id`,
		tenantID, req.Name, req.Scope, req.EntityID, req.Reason,
		strings.TrimSpace(req.MatterRef), p.User.ID).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "compliance.legal_hold_placed", EntityType: "legal_hold", EntityID: &id,
		After: map[string]any{"scope": req.Scope, "matter_ref": req.MatterRef,
			"reason": req.Reason},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleReleaseLegalHold(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "privacy.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Notes string `json:"notes"`
	}
	_ = decodeJSON(w, r, &req)
	tenantID := p.ActiveTenant.ID
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE legal_holds SET status='released', released_by=$3, released_at=now(),
		    release_notes=NULLIF($4,'')
		WHERE tenant_id=$1 AND id=$2 AND status='active'`,
		tenantID, id, p.User.ID, strings.TrimSpace(req.Notes))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, invalid("hold", "INVALID_STATE", "Hold is not active."))
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "compliance.legal_hold_released", EntityType: "legal_hold", EntityID: &id,
		After: map[string]any{"notes": req.Notes}, CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusOK, map[string]string{"status": "released"}, nil)
}
