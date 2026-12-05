package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/identity"
)

type savedView struct {
	ID         string         `json:"id"`
	EntityType string         `json:"entity_type"`
	Name       string         `json:"name"`
	Filters    map[string]any `json:"filters"`
	IsShared   bool           `json:"is_shared"`
	OwnerID    string         `json:"owner_id"`
	CreatedAt  time.Time      `json:"created_at"`
}

func (a *API) handleListSavedViews(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	entityType := strings.TrimSpace(r.URL.Query().Get("entity_type"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, entity_type, name, filters, is_shared, user_id::text, created_at
		FROM saved_views
		WHERE tenant_id=$1 AND ($2='' OR entity_type=$2) AND (user_id=$3 OR is_shared)
		ORDER BY is_shared, name`, p.ActiveTenant.ID, entityType, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []savedView{}
	for rows.Next() {
		var view savedView
		var raw []byte
		if err := rows.Scan(&view.ID, &view.EntityType, &view.Name, &raw, &view.IsShared,
			&view.OwnerID, &view.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		_ = json.Unmarshal(raw, &view.Filters)
		if view.Filters == nil {
			view.Filters = map[string]any{}
		}
		out = append(out, view)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateSavedView(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	var req struct {
		EntityType string         `json:"entity_type"`
		Name       string         `json:"name"`
		Filters    map[string]any `json:"filters"`
		IsShared   bool           `json:"is_shared"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.EntityType = strings.TrimSpace(req.EntityType)
	req.Name = strings.TrimSpace(req.Name)
	if req.EntityType == "" || len(req.EntityType) > 40 {
		a.fail(w, r, invalid("entity_type", "INVALID", "Entity type is required."))
		return
	}
	if len(req.Name) < 2 || len(req.Name) > 120 {
		a.fail(w, r, invalid("name", "OUT_OF_RANGE", "View name must be between 2 and 120 characters."))
		return
	}
	raw, _ := json.Marshal(req.Filters)
	var id string
	err := a.pool.QueryRow(r.Context(), `
		INSERT INTO saved_views (tenant_id, user_id, entity_type, name, filters, is_shared)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (tenant_id, user_id, entity_type, name)
		DO UPDATE SET filters=EXCLUDED.filters, is_shared=EXCLUDED.is_shared, updated_at=now()
		RETURNING id`, p.ActiveTenant.ID, p.User.ID, req.EntityType, req.Name, raw, req.IsShared).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleDeleteSavedView(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM saved_views WHERE tenant_id=$1 AND id=$2 AND (user_id=$3 OR $4)`,
		p.ActiveTenant.ID, id, p.User.ID, p.Can("settings.manage"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
