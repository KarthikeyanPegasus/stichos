package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/integrations"
)

func (a *API) handleListLocalCalendarEvents(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "calendar.view") {
		return
	}
	from, err := parseDate(r.URL.Query().Get("from"), "from")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	to, err := parseDate(r.URL.Query().Get("to"), "to")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, title, description, event_date::text, source,
		       COALESCE(sync_provider,''), COALESCE(external_id,''), last_synced_at, created_at
		FROM calendar_local_events
		WHERE tenant_id=$1 AND event_date BETWEEN $2 AND $3
		ORDER BY event_date, title`, p.ActiveTenant.ID, from, to)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, title, description, date, source, provider, externalID string
		var lastSynced *time.Time
		var createdAt time.Time
		if err := rows.Scan(&id, &title, &description, &date, &source, &provider, &externalID,
			&lastSynced, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "title": title, "description": description,
			"date": date, "source": source, "sync_provider": provider,
			"external_id": externalID, "last_synced_at": lastSynced, "created_at": createdAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateLocalCalendarEvent(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "calendar.edit") {
		return
	}
	var req struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Date        string `json:"date"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" || len(req.Title) > 240 {
		a.fail(w, r, invalid("title", "REQUIRED", "Event title is required."))
		return
	}
	date, err := parseDate(req.Date, "date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO calendar_local_events (tenant_id, title, description, event_date, source, created_by)
		VALUES ($1,$2,$3,$4,'local',$5) RETURNING id`,
		p.ActiveTenant.ID, req.Title, strings.TrimSpace(req.Description), date.Format("2006-01-02"),
		p.User.ID).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleUpdateLocalCalendarEvent(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "calendar.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Title       *string `json:"title"`
		Description *string `json:"description"`
		Date        *string `json:"date"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var date any
	if req.Date != nil {
		parsed, err := parseDate(*req.Date, "date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		date = parsed.Format("2006-01-02")
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE calendar_local_events
		SET title=COALESCE($3,title), description=COALESCE($4,description),
		    event_date=COALESCE($5,event_date), updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, req.Title, req.Description, date)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}

func (a *API) handleDeleteLocalCalendarEvent(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "calendar.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var provider, externalID string
	err := a.pool.QueryRow(r.Context(), `
		SELECT COALESCE(sync_provider,''), COALESCE(external_id,'')
		FROM calendar_local_events WHERE tenant_id=$1 AND id=$2`, tenantID, id).
		Scan(&provider, &externalID)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if externalID != "" && provider != "" {
		config, enabled, err := a.integrationConfig(r.Context(), tenantID, "calendar", provider)
		if err == nil && enabled {
			if provider == "google_calendar" {
				err = integrations.DeleteGoogleCalendarEvent(r.Context(), config, externalID)
			} else if provider == "outlook_calendar" {
				err = integrations.DeleteOutlookCalendarEvent(r.Context(), config, externalID)
			}
			if err != nil {
				a.markIntegrationCheck(r.Context(), tenantID, "calendar", provider, "delete error: "+err.Error())
				a.fail(w, r, err)
				return
			}
		}
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM calendar_local_events WHERE tenant_id=$1 AND id=$2`, tenantID, id)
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

type syncedLocalEvent struct {
	ID          string
	Title       string
	Description string
	Date        string
	ExternalID  string
}

// handleSyncCalendarWriteback pulls provider events into the workspace and pushes
// local/newly edited events back to the provider.
func (a *API) handleSyncCalendarWriteback(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	provider := strings.ToLower(r.PathValue("provider"))
	if provider != "google_calendar" && provider != "outlook_calendar" {
		a.fail(w, r, invalid("provider", "INVALID", "Calendar provider must be google_calendar or outlook_calendar."))
		return
	}
	config, enabled, err := a.integrationConfig(r.Context(), p.ActiveTenant.ID, "calendar", provider)
	if err != nil || !enabled {
		a.fail(w, r, invalid("integration", "NOT_CONFIGURED", "Enable this calendar integration first."))
		return
	}
	from := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	to := time.Now().AddDate(0, 0, 180).Format("2006-01-02")
	if value := r.URL.Query().Get("from"); value != "" {
		if parsed, err := parseDate(value, "from"); err == nil {
			from = parsed.Format("2006-01-02")
		}
	}
	if value := r.URL.Query().Get("to"); value != "" {
		if parsed, err := parseDate(value, "to"); err == nil {
			to = parsed.Format("2006-01-02")
		}
	}
	tenantID := p.ActiveTenant.ID

	var remote []integrations.RemoteCalendarEvent
	if provider == "google_calendar" {
		remote, err = integrations.PullGoogleCalendar(r.Context(), config, from, to)
	} else {
		remote, err = integrations.PullOutlookCalendar(r.Context(), config, from, to)
	}
	if err != nil {
		a.markIntegrationCheck(r.Context(), tenantID, "calendar", provider, "sync error: "+err.Error())
		a.fail(w, r, err)
		return
	}
	pulled := 0
	for _, event := range remote {
		if event.ExternalID == "" || event.Date == "" {
			continue
		}
		updated := event.UpdatedAt
		if updated.IsZero() {
			updated = time.Now().UTC()
		}
		tag, err := a.pool.Exec(r.Context(), `
			INSERT INTO calendar_local_events
				(tenant_id, title, description, event_date, source, sync_provider, external_id,
				 external_updated_at, last_synced_at)
			VALUES ($1,$2,$3,$4,$5,$5,$6,$7,now())
			ON CONFLICT (tenant_id, source, external_id) WHERE external_id IS NOT NULL
			DO UPDATE SET title=EXCLUDED.title, description=EXCLUDED.description,
			    event_date=EXCLUDED.event_date, external_updated_at=EXCLUDED.external_updated_at,
			    last_synced_at=now(), updated_at=now()
			WHERE calendar_local_events.updated_at <= EXCLUDED.external_updated_at`,
			tenantID, truncateText(event.Summary, 240), event.Description, event.Date, provider,
			event.ExternalID, updated)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if tag.RowsAffected() > 0 {
			pulled++
		}
	}

	rows, err := a.pool.Query(r.Context(), `
		SELECT id, title, description, event_date::text, COALESCE(external_id,'')
		FROM calendar_local_events
		WHERE tenant_id=$1 AND event_date BETWEEN $2 AND $3
		  AND (
		    (source='local' AND (sync_provider IS NULL OR sync_provider=$4)
		     AND (last_synced_at IS NULL OR updated_at > last_synced_at))
		    OR (source=$4 AND external_id IS NOT NULL AND updated_at > last_synced_at)
		  )
		ORDER BY event_date LIMIT 200`, tenantID, from, to, provider)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	pending := []syncedLocalEvent{}
	for rows.Next() {
		var item syncedLocalEvent
		if err := rows.Scan(&item.ID, &item.Title, &item.Description, &item.Date, &item.ExternalID); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		pending = append(pending, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}

	pushed := 0
	for _, item := range pending {
		calendarItem := integrations.CalendarItem{ID: item.ID, Summary: item.Title,
			Description: item.Description, Date: item.Date}
		var externalID string
		if provider == "google_calendar" {
			externalID, err = integrations.UpsertGoogleCalendarEvent(r.Context(), config, item.ExternalID, calendarItem)
		} else {
			externalID, err = integrations.UpsertOutlookCalendarEvent(r.Context(), config, item.ExternalID, calendarItem)
		}
		if err != nil {
			a.markIntegrationCheck(r.Context(), tenantID, "calendar", provider, "write-back error: "+err.Error())
			a.fail(w, r, err)
			return
		}
		if _, err := a.pool.Exec(r.Context(), `
			UPDATE calendar_local_events
			SET external_id=$3, sync_provider=$4, last_synced_at=now(), updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, item.ID, externalID, provider); err != nil {
			a.fail(w, r, err)
			return
		}
		pushed++
	}
	a.markIntegrationCheck(r.Context(), tenantID, "calendar", provider,
		"two-way sync: pulled "+strconv.Itoa(pulled)+", pushed "+strconv.Itoa(pushed))
	_ = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "calendar.writeback_synced", EntityType: "calendar",
			After:         map[string]any{"provider": provider, "pulled": pulled, "pushed": pushed},
			CorrelationID: correlationID(r.Context()),
		})
	})
	writeData(w, http.StatusOK, map[string]any{
		"provider": provider, "pulled": pulled, "pushed": pushed, "from": from, "to": to,
	}, nil)
}
