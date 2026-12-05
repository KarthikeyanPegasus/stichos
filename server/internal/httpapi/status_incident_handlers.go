package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

type incidentUpdate struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

type serviceIncident struct {
	ID            string           `json:"id"`
	Title         string           `json:"title"`
	Severity      string           `json:"severity"`
	Status        string           `json:"status"`
	ImpactSummary string           `json:"impact_summary"`
	Components    []string         `json:"components"`
	StartedAt     time.Time        `json:"started_at"`
	ResolvedAt    *time.Time       `json:"resolved_at,omitempty"`
	CreatedAt     time.Time        `json:"created_at"`
	UpdatedAt     time.Time        `json:"updated_at"`
	Updates       []incidentUpdate `json:"updates,omitempty"`
}

var statusComponents = []map[string]string{
	{"key": "api", "name": "API and integrations"},
	{"key": "admin", "name": "Admin workspace"},
	{"key": "storefront", "name": "Buyer storefront"},
	{"key": "portal", "name": "Buyer portal"},
	{"key": "payments", "name": "Payments"},
	{"key": "notifications", "name": "Email and notifications"},
}

func componentExists(key string) bool {
	for _, component := range statusComponents {
		if component["key"] == key {
			return true
		}
	}
	return false
}

func validIncidentSeverity(v string) bool {
	switch v {
	case "minor", "major", "critical", "maintenance":
		return true
	}
	return false
}

func validIncidentStatus(v string) bool {
	switch v {
	case "investigating", "identified", "monitoring", "resolved", "maintenance":
		return true
	}
	return false
}

const incidentSelect = `
	SELECT id, title, severity, status, impact_summary, components, started_at, resolved_at,
	       created_at, updated_at
	FROM service_incidents`

func scanIncident(row rowScanner) (serviceIncident, error) {
	var inc serviceIncident
	var raw []byte
	err := row.Scan(&inc.ID, &inc.Title, &inc.Severity, &inc.Status, &inc.ImpactSummary, &raw,
		&inc.StartedAt, &inc.ResolvedAt, &inc.CreatedAt, &inc.UpdatedAt)
	if err == nil {
		_ = json.Unmarshal(raw, &inc.Components)
		if inc.Components == nil {
			inc.Components = []string{}
		}
	}
	return inc, err
}

func (a *API) loadIncidentUpdates(r *http.Request, incidentID string) ([]incidentUpdate, error) {
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, status, body, created_at FROM incident_updates
		WHERE incident_id=$1 ORDER BY created_at`, incidentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []incidentUpdate{}
	for rows.Next() {
		var u incidentUpdate
		if err := rows.Scan(&u.ID, &u.Status, &u.Body, &u.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (a *API) handlePublicStatus(w http.ResponseWriter, r *http.Request) {
	rows, err := a.pool.Query(r.Context(), incidentSelect+`
		WHERE status <> 'resolved' OR resolved_at > now() - interval '30 days'
		ORDER BY started_at DESC LIMIT 100`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	incidents := []serviceIncident{}
	for rows.Next() {
		inc, err := scanIncident(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		incidents = append(incidents, inc)
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	// Load the communication timeline only for incidents that are shown.
	for i := range incidents {
		updates, err := a.loadIncidentUpdates(r, incidents[i].ID)
		if err == nil {
			incidents[i].Updates = updates
		}
	}
	active := []serviceIncident{}
	recent := []serviceIncident{}
	componentState := map[string]string{}
	overall := "operational"
	for _, inc := range incidents {
		if inc.Status == "resolved" {
			recent = append(recent, inc)
			continue
		}
		active = append(active, inc)
		state := "degraded_performance"
		if inc.Severity == "critical" || inc.Severity == "major" {
			state = "major_outage"
		}
		if inc.Status == "maintenance" || inc.Severity == "maintenance" {
			state = "maintenance"
		}
		for _, key := range inc.Components {
			if current, ok := componentState[key]; !ok || stateRank(state) > stateRank(current) {
				componentState[key] = state
			}
		}
		if stateRank(state) > stateRank(overall) {
			overall = state
		}
	}
	components := []map[string]string{}
	for _, component := range statusComponents {
		state := componentState[component["key"]]
		if state == "" {
			state = "operational"
		}
		components = append(components, map[string]string{
			"key": component["key"], "name": component["name"], "status": state,
		})
	}
	writeData(w, http.StatusOK, map[string]any{
		"status": overall, "updated_at": time.Now().UTC(),
		"components": components, "active_incidents": active, "recent_incidents": recent,
	}, nil)
}

func stateRank(state string) int {
	switch state {
	case "major_outage":
		return 3
	case "maintenance":
		return 2
	case "degraded_performance":
		return 1
	}
	return 0
}

func (a *API) handleListIncidents(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := a.pool.Query(r.Context(), incidentSelect+` ORDER BY started_at DESC LIMIT 200`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []serviceIncident{}
	for rows.Next() {
		inc, err := scanIncident(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, inc)
	}
	for i := range out {
		updates, err := a.loadIncidentUpdates(r, out[i].ID)
		if err == nil {
			out[i].Updates = updates
		}
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateIncident(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		Title         string   `json:"title"`
		Severity      string   `json:"severity"`
		Status        string   `json:"status"`
		ImpactSummary string   `json:"impact_summary"`
		Components    []string `json:"components"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	req.ImpactSummary = strings.TrimSpace(req.ImpactSummary)
	if req.Severity == "" {
		req.Severity = "minor"
	}
	if req.Status == "" {
		if req.Severity == "maintenance" {
			req.Status = "maintenance"
		} else {
			req.Status = "investigating"
		}
	}
	if len(req.Title) < 3 || len(req.Title) > 200 || len(req.ImpactSummary) < 10 {
		a.fail(w, r, invalid("title", "INVALID", "Give a title of 3–200 characters and an impact summary of at least 10 characters."))
		return
	}
	if !validIncidentSeverity(req.Severity) || !validIncidentStatus(req.Status) {
		a.fail(w, r, invalid("severity", "INVALID", "Unknown incident severity or status."))
		return
	}
	for _, key := range req.Components {
		if !componentExists(key) {
			a.fail(w, r, invalid("components", "INVALID", "Unknown status-page component: "+key))
			return
		}
	}
	if req.Components == nil {
		req.Components = []string{}
	}
	raw, _ := json.Marshal(req.Components)
	var id string
	err := a.pool.QueryRow(r.Context(), `
		INSERT INTO service_incidents
			(title, severity, status, impact_summary, components, created_by, resolved_at)
		VALUES ($1,$2,$3::text,$4,$5::jsonb,$6,CASE WHEN $3::text='resolved' THEN now() ELSE NULL END)
		RETURNING id`, req.Title, req.Severity, req.Status, req.ImpactSummary, raw, p.User.ID).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	_, _ = a.pool.Exec(r.Context(), `
		INSERT INTO incident_updates (incident_id, status, body, created_by)
		VALUES ($1,$2,$3,$4)`, id, req.Status, req.ImpactSummary, p.User.ID)
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		ActorUserID: &p.User.ID, Action: "incident.created", EntityType: "service_incident",
		EntityID: &id, After: map[string]any{"title": req.Title, "severity": req.Severity,
			"status": req.Status, "components": req.Components},
		CorrelationID: correlationID(r.Context()),
	})
	inc, err := scanIncident(a.pool.QueryRow(r.Context(), incidentSelect+` WHERE id=$1`, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	inc.Updates, _ = a.loadIncidentUpdates(r, id)
	writeData(w, http.StatusCreated, inc, nil)
}

func (a *API) handleAddIncidentUpdate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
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
		Body   string `json:"body"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Body = strings.TrimSpace(req.Body)
	if !validIncidentStatus(req.Status) {
		a.fail(w, r, invalid("status", "INVALID", "Unknown incident status."))
		return
	}
	if len(req.Body) < 5 {
		a.fail(w, r, invalid("body", "TOO_SHORT", "Write an update of at least 5 characters."))
		return
	}
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM service_incidents WHERE id=$1)`, id).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO incident_updates (incident_id, status, body, created_by)
		VALUES ($1,$2,$3,$4)`, id, req.Status, req.Body, p.User.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `
		UPDATE service_incidents
		SET status=$2::text, updated_at=now(),
		    resolved_at=CASE WHEN $2::text='resolved' THEN COALESCE(resolved_at, now()) ELSE NULL END
		WHERE id=$1`, id, req.Status); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		ActorUserID: &p.User.ID, Action: "incident.updated", EntityType: "service_incident",
		EntityID: &id, After: map[string]any{"status": req.Status, "body": req.Body},
		CorrelationID: correlationID(r.Context()),
	})
	inc, err := scanIncident(a.pool.QueryRow(r.Context(), incidentSelect+` WHERE id=$1`, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	inc.Updates, _ = a.loadIncidentUpdates(r, id)
	writeData(w, http.StatusOK, inc, nil)
}
