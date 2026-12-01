package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/identity"
)

type tenantShift struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
	Sequence  int    `json:"sequence"`
	Status    string `json:"status"`
}

type tenantShiftInput struct {
	Name      string `json:"name"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
	Sequence  *int   `json:"sequence"`
	Status    string `json:"status"`
}

func normalizeShiftTime(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	for _, layout := range []string{"15:04", "15:04:05"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.Format("15:04"), true
		}
	}
	return "", false
}

func (a *API) handleListTenantShifts(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, name, to_char(start_time, 'HH24:MI'), to_char(end_time, 'HH24:MI'), sequence, status
		FROM tenant_shifts WHERE tenant_id = $1 ORDER BY sequence, name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []tenantShift{}
	for rows.Next() {
		var s tenantShift
		if err := rows.Scan(&s.ID, &s.Name, &s.StartTime, &s.EndTime, &s.Sequence, &s.Status); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, s)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) validateShiftInput(req *tenantShiftInput, fallbackSequence int) error {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 80 {
		return invalid("name", "REQUIRED", "Shift name is required and must be 80 characters or fewer.")
	}
	start, ok := normalizeShiftTime(req.StartTime)
	if !ok {
		return invalid("start_time", "INVALID_TIME", "Use HH:MM for the shift start time.")
	}
	end, ok := normalizeShiftTime(req.EndTime)
	if !ok {
		return invalid("end_time", "INVALID_TIME", "Use HH:MM for the shift end time.")
	}
	req.StartTime, req.EndTime = start, end
	if req.Sequence == nil {
		req.Sequence = &fallbackSequence
	}
	if *req.Sequence < 1 || *req.Sequence > 99 {
		return invalid("sequence", "OUT_OF_RANGE", "Sequence must be between 1 and 99.")
	}
	if req.Status == "" {
		req.Status = "active"
	}
	if req.Status != "active" && req.Status != "inactive" {
		return invalid("status", "INVALID", "Status must be active or inactive.")
	}
	return nil
}

func (a *API) handleCreateTenantShift(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req tenantShiftInput
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var next int
	_ = a.pool.QueryRow(r.Context(), `SELECT COALESCE(max(sequence), 0) + 1 FROM tenant_shifts WHERE tenant_id = $1`,
		p.ActiveTenant.ID).Scan(&next)
	if err := a.validateShiftInput(&req, next); err != nil {
		a.fail(w, r, err)
		return
	}
	var s tenantShift
	err := a.pool.QueryRow(r.Context(), `
		INSERT INTO tenant_shifts (tenant_id, name, start_time, end_time, sequence, status)
		VALUES ($1,$2,$3::time,$4::time,$5,$6)
		RETURNING id, name, to_char(start_time, 'HH24:MI'), to_char(end_time, 'HH24:MI'), sequence, status`,
		p.ActiveTenant.ID, req.Name, req.StartTime, req.EndTime, *req.Sequence, req.Status,
	).Scan(&s.ID, &s.Name, &s.StartTime, &s.EndTime, &s.Sequence, &s.Status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, s, nil)
}

func (a *API) handleUpdateTenantShift(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var current tenantShift
	err := a.pool.QueryRow(r.Context(), `
		SELECT id, name, to_char(start_time, 'HH24:MI'), to_char(end_time, 'HH24:MI'), sequence, status
		FROM tenant_shifts WHERE tenant_id = $1 AND id = $2`, p.ActiveTenant.ID, id,
	).Scan(&current.ID, &current.Name, &current.StartTime, &current.EndTime, &current.Sequence, &current.Status)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req tenantShiftInput
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Name == "" {
		req.Name = current.Name
	}
	if req.StartTime == "" {
		req.StartTime = current.StartTime
	}
	if req.EndTime == "" {
		req.EndTime = current.EndTime
	}
	if req.Status == "" {
		req.Status = current.Status
	}
	if err := a.validateShiftInput(&req, current.Sequence); err != nil {
		a.fail(w, r, err)
		return
	}
	var s tenantShift
	err = a.pool.QueryRow(r.Context(), `
		UPDATE tenant_shifts SET name=$3, start_time=$4::time, end_time=$5::time,
		       sequence=$6, status=$7, updated_at=now()
		WHERE tenant_id=$1 AND id=$2
		RETURNING id, name, to_char(start_time, 'HH24:MI'), to_char(end_time, 'HH24:MI'), sequence, status`,
		p.ActiveTenant.ID, id, req.Name, req.StartTime, req.EndTime, *req.Sequence, req.Status,
	).Scan(&s.ID, &s.Name, &s.StartTime, &s.EndTime, &s.Sequence, &s.Status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, s, nil)
}

func (a *API) handleDeleteTenantShift(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM tenant_shifts WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id)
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
