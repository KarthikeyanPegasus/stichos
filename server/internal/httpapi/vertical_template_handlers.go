package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

type verticalTemplate struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	RouteName   string `json:"route_name"`
	Stages      []struct {
		Name       string `json:"name"`
		StageCode  string `json:"stage_code"`
		QCRequired bool   `json:"qc_required"`
	} `json:"stages"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (a *API) handleListVerticalTemplates(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT key, name, description, route_name, stages FROM vertical_templates ORDER BY sort_order, name`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var key, name, description, routeName string
		var raw []byte
		if err := rows.Scan(&key, &name, &description, &routeName, &raw); err != nil {
			a.fail(w, r, err)
			return
		}
		var stages any
		_ = json.Unmarshal(raw, &stages)
		out = append(out, map[string]any{"key": key, "name": name, "description": description,
			"route_name": routeName, "stages": stages})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleApplyVerticalTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.create") {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	var routeName string
	var raw []byte
	if err := a.pool.QueryRow(r.Context(), `
		SELECT route_name, stages FROM vertical_templates WHERE key=$1`, key).Scan(&routeName, &raw); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var stages []struct {
		Name       string `json:"name"`
		StageCode  string `json:"stage_code"`
		QCRequired bool   `json:"qc_required"`
	}
	if err := json.Unmarshal(raw, &stages); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var routeID, code string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		generated, err := numbering.Next(r.Context(), tx, tenantID, "route", "RTE-", 3)
		if err != nil {
			return err
		}
		code = generated
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO production_routes (tenant_id, code, name) VALUES ($1,$2,$3) RETURNING id`,
			tenantID, code, routeName).Scan(&routeID); err != nil {
			return err
		}
		for i, stage := range stages {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO production_route_stages
					(tenant_id, route_id, stage_code, name, sequence, qc_required)
				VALUES ($1,$2,$3,$4,$5,$6)`,
				tenantID, routeID, stage.StageCode, stage.Name, i+1, stage.QCRequired); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "production_route.created", EntityType: "production_route", EntityID: &routeID,
			After:         map[string]any{"template": key, "stages": len(stages)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{
		"route_id": routeID, "route_code": code, "route_name": routeName, "stages": len(stages),
	}, nil)
}
