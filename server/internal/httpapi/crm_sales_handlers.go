package httpapi

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

func refreshLeadNextFollowUp(ctx context.Context, q crmQuerier, leadID string) error {
	_, err := q.Exec(ctx, `
		UPDATE crm_leads SET next_follow_up_at = (
			SELECT min(due_at) FROM crm_follow_up_tasks WHERE lead_id=$1 AND status='open'
		) WHERE id=$1`, leadID)
	return err
}

// transitionLeadStatusTx records a status change with history and activity.
func transitionLeadStatusTx(ctx context.Context, tx pgx.Tx, actorUserID, leadID, toStatus, reason string) error {
	var current string
	if err := tx.QueryRow(ctx, `SELECT status_code FROM crm_leads WHERE id=$1 FOR UPDATE`, leadID).Scan(&current); err != nil {
		return err
	}
	if current == toStatus {
		return nil
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM crm_pipeline_stages WHERE code=$1 AND active)`, toStatus).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE crm_leads SET status_code=$2, updated_at=now() WHERE id=$1`, leadID, toStatus); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO crm_lead_status_history (lead_id, from_status_code, to_status_code, changed_by, reason)
		VALUES ($1,$2,$3,$4,$5)`, leadID, current, toStatus, actorUserID, nullableString(reason)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
		VALUES ($1,'status_change',$2,$3,$4,$5)`,
		leadID, "Status changed to "+toStatus, nullableString(reason),
		map[string]any{"from": current, "to": toStatus}, actorUserID); err != nil {
		return err
	}
	if crm.StageStopStatuses(toStatus) {
		if _, err := tx.Exec(ctx, `
			UPDATE crm_campaign_recipients SET status='stopped', stop_reason=$2, updated_at=now()
			WHERE lead_id=$1 AND status IN ('active','pending','paused')`, leadID, "lead_"+toStatus); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Follow-up tasks
// ---------------------------------------------------------------------------

func (a *API) handleCRMListFollowUps(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	settings, _ := loadCRMSettings(r.Context(), a.pool)
	tz := settingString(settings, "timezone", crm.DefaultTimezone)
	view := r.URL.Query().Get("view")
	leadID := strings.TrimSpace(r.URL.Query().Get("lead_id"))
	assignedTo := strings.TrimSpace(r.URL.Query().Get("assigned_to"))

	if view == "no_next_action" {
		rows, err := queryMaps(r.Context(), a.pool, `
			SELECT l.id::text AS id, l.lead_number, c.name AS company_name, l.contact_name, l.email::text AS email,
			       l.phone, l.status_code, s.name AS status_name, l.current_lead_score, l.priority,
			       l.assigned_to::text AS assigned_to, u.display_name AS assigned_to_name,
			       l.last_contacted_at, l.created_at
			FROM crm_leads l
			JOIN crm_companies c ON c.id=l.company_id
			JOIN crm_pipeline_stages s ON s.code=l.status_code
			LEFT JOIN users u ON u.id=l.assigned_to
			WHERE l.merged_into_id IS NULL
			  AND l.next_follow_up_at IS NULL
			  AND NOT (l.status_code IN ('converted','not_interested','lost'))
			ORDER BY l.current_lead_score DESC, l.created_at DESC LIMIT 200`)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeData(w, http.StatusOK, rows, map[string]any{"view": view})
		return
	}
	where := []string{"1=1"}
	args := []any{}
	if view == "today" {
		args = append(args, tz)
	}
	if leadID != "" {
		args = append(args, leadID)
		where = append(where, "$"+itoa(len(args))+" = f.lead_id::text")
	}
	if assignedTo != "" {
		args = append(args, assignedTo)
		if assignedTo == "unassigned" {
			where = append(where, "f.assigned_to IS NULL")
		} else {
			where = append(where, "f.assigned_to::text = $"+itoa(len(args)))
		}
	}
	switch view {
	case "today":
		where = append(where, "f.status='open' AND (f.due_at AT TIME ZONE $1)::date = (now() AT TIME ZONE $1)::date")
		_ = tz
	case "overdue":
		where = append(where, "f.status='open' AND f.due_at < now()")
	case "upcoming":
		where = append(where, "f.status='open' AND f.due_at >= now()")
	case "completed":
		where = append(where, "f.status='completed'")
	case "cancelled":
		where = append(where, "f.status='cancelled'")
	default:
		where = append(where, "1=1")
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT f.id::text AS id, f.lead_id::text AS lead_id, l.lead_number, c.name AS company_name,
		       l.contact_name, l.email::text AS email, l.phone, l.status_code, l.current_lead_score,
		       f.type, f.title, f.notes, f.assigned_to::text AS assigned_to, u.display_name AS assigned_to_name,
		       f.due_at, f.reminder_at, f.reminder_schedule, f.status, f.outcome, f.completed_at, f.created_at
		FROM crm_follow_up_tasks f
		JOIN crm_leads l ON l.id=f.lead_id
		JOIN crm_companies c ON c.id=l.company_id
		LEFT JOIN users u ON u.id=f.assigned_to
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY CASE WHEN f.status='open' THEN 0 ELSE 1 END, f.due_at ASC LIMIT 300`, args...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, map[string]any{"view": view})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func parseTimePtr(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return &t, nil
	}
	if t, err := time.Parse("2006-01-02T15:04", raw); err == nil {
		return &t, nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return &t, nil
	}
	return nil, invalid("due_at", "INVALID", "Use an ISO-8601 date/time.")
}

func (a *API) loadFollowUp(ctx context.Context, id string) (map[string]any, error) {
	return queryOneMap(ctx, a.pool, `
		SELECT f.id::text AS id, f.lead_id::text AS lead_id, f.type, f.title, f.notes,
		       f.assigned_to::text AS assigned_to, f.due_at, f.reminder_at, f.reminder_schedule,
		       f.status, f.outcome, f.completed_at, f.created_at
		FROM crm_follow_up_tasks f WHERE f.id=$1`, id)
}

func (a *API) handleCRMCreateFollowUp(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		LeadID           string         `json:"lead_id"`
		Type             string         `json:"type"`
		Title            string         `json:"title"`
		Notes            string         `json:"notes"`
		AssignedTo       *string        `json:"assigned_to"`
		DueAt            string         `json:"due_at"`
		ReminderAt       string         `json:"reminder_at"`
		ReminderSchedule map[string]any `json:"reminder_schedule"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if !validUUIDOrEmpty(req.LeadID) || req.LeadID == "" {
		a.fail(w, r, invalid("lead_id", "REQUIRED", "Lead is required."))
		return
	}
	validTypes := map[string]bool{"email": true, "phone_call": true, "whatsapp": true, "product_demo": true, "in_person_meeting": true, "internal_research": true, "commercial_discussion": true}
	if !validTypes[req.Type] {
		a.fail(w, r, invalid("type", "INVALID", "Follow-up type is not supported."))
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		a.fail(w, r, invalid("title", "REQUIRED", "Follow-up title is required."))
		return
	}
	dueAt, err := parseTimePtr(req.DueAt)
	if err != nil || dueAt == nil {
		a.fail(w, r, invalid("due_at", "REQUIRED", "Due date/time is required."))
		return
	}
	reminderAt, err := parseTimePtr(req.ReminderAt)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if req.AssignedTo != nil && !validUUIDOrEmpty(*req.AssignedTo) {
		a.fail(w, r, invalid("assigned_to", "INVALID", "Assigned user is invalid."))
		return
	}
	if req.AssignedTo == nil || strings.TrimSpace(*req.AssignedTo) == "" {
		req.AssignedTo = &p.User.ID
	}
	scheduleJSON, _ := json.Marshal(req.ReminderSchedule)
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM crm_leads WHERE id=$1 AND merged_into_id IS NULL)`, req.LeadID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return invalid("lead_id", "NOT_FOUND", "Lead does not exist.")
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO crm_follow_up_tasks
				(lead_id, type, title, notes, assigned_to, due_at, reminder_at, reminder_schedule, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id::text`,
			req.LeadID, req.Type, strings.TrimSpace(req.Title), nullableString(req.Notes),
			*req.AssignedTo, *dueAt, reminderAt, string(scheduleJSON), p.User.ID).Scan(&id); err != nil {
			return err
		}
		if err := refreshLeadNextFollowUp(r.Context(), tx, req.LeadID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
			VALUES ($1,'task',$2,$3,$4,$5)`,
			req.LeadID, "Follow-up scheduled: "+strings.TrimSpace(req.Title), nullableString(req.Notes),
			map[string]any{"follow_up_id": id, "type": req.Type, "due_at": dueAt}, p.User.ID); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.follow_up_created", "crm_follow_up", id, nil, req, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := a.loadFollowUp(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, row, nil)
}

func (a *API) handleCRMUpdateFollowUp(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Type             *string        `json:"type"`
		Title            *string        `json:"title"`
		Notes            *string        `json:"notes"`
		AssignedTo       *string        `json:"assigned_to"`
		DueAt            *string        `json:"due_at"`
		ReminderAt       *string        `json:"reminder_at"`
		ReminderSchedule map[string]any `json:"reminder_schedule"`
		Status           *string        `json:"status"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var dueAt, reminderAt *time.Time
	if req.DueAt != nil {
		t, err := parseTimePtr(*req.DueAt)
		if err != nil || t == nil {
			a.fail(w, r, invalid("due_at", "INVALID", "Due date/time is invalid."))
			return
		}
		dueAt = t
	}
	if req.ReminderAt != nil {
		t, err := parseTimePtr(*req.ReminderAt)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		reminderAt = t
	}
	if req.Status != nil {
		switch *req.Status {
		case "open", "cancelled":
		default:
			a.fail(w, r, invalid("status", "INVALID", "Use the complete endpoint to complete a follow-up."))
			return
		}
	}
	var scheduleJSON any
	if req.ReminderSchedule != nil {
		raw, _ := json.Marshal(req.ReminderSchedule)
		scheduleJSON = string(raw)
	}
	var leadID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var before map[string]any
		var err error
		before, err = queryOneMap(r.Context(), tx, `
			SELECT id::text AS id, lead_id::text AS lead_id, type, title, notes, assigned_to::text AS assigned_to,
			       due_at, reminder_at, status, outcome, completed_at
			FROM crm_follow_up_tasks WHERE id=$1 FOR UPDATE`, id)
		if err != nil {
			return err
		}
		leadID = asString(before["lead_id"])
		if req.Type != nil {
			valid := map[string]bool{"email": true, "phone_call": true, "whatsapp": true, "product_demo": true, "in_person_meeting": true, "internal_research": true, "commercial_discussion": true}
			if !valid[*req.Type] {
				return invalid("type", "INVALID", "Follow-up type is not supported.")
			}
		}
		if req.AssignedTo != nil && !validUUIDOrEmpty(*req.AssignedTo) {
			return invalid("assigned_to", "INVALID", "Assigned user is invalid.")
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_follow_up_tasks SET
				type=COALESCE($2, type), title=COALESCE($3, title), notes=COALESCE($4, notes),
				assigned_to=CASE WHEN $5::boolean THEN $6::uuid ELSE assigned_to END,
				due_at=COALESCE($7, due_at),
				reminder_at=CASE WHEN $8::boolean THEN $9 ELSE reminder_at END,
				reminder_schedule=COALESCE($10::jsonb, reminder_schedule),
				status=COALESCE($11, status),
				completed_at=CASE WHEN $11 = 'cancelled' THEN now() ELSE completed_at END,
				updated_at=now()
			WHERE id=$1`,
			id, req.Type, nullableStringPtr(req.Title), req.Notes,
			req.AssignedTo != nil, nullableStringPtr(req.AssignedTo),
			dueAt, req.ReminderAt != nil, reminderAt, scheduleJSON, req.Status); err != nil {
			return err
		}
		if err := refreshLeadNextFollowUp(r.Context(), tx, leadID); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.follow_up_updated", "crm_follow_up", id, before, req, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := a.loadFollowUp(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, row, nil)
}

func (a *API) handleCRMCompleteFollowUp(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Outcome string `json:"outcome"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var leadID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `SELECT lead_id::text FROM crm_follow_up_tasks WHERE id=$1 FOR UPDATE`, id).Scan(&leadID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_follow_up_tasks SET status='completed', outcome=$2, completed_at=now(), completed_by=$3, updated_at=now()
			WHERE id=$1`, id, nullableString(req.Outcome), p.User.ID); err != nil {
			return err
		}
		if err := refreshLeadNextFollowUp(r.Context(), tx, leadID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
			VALUES ($1,'task','Follow-up completed',$2,$3,$4)`,
			leadID, nullableString(req.Outcome), map[string]any{"follow_up_id": id}, p.User.ID); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.follow_up_completed", "crm_follow_up", id, nil, map[string]any{"outcome": req.Outcome}, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := a.loadFollowUp(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, row, nil)
}

// ---------------------------------------------------------------------------
// Meetings
// ---------------------------------------------------------------------------

const meetingSelect = `
	SELECT m.id::text AS id, m.lead_id::text AS lead_id, l.lead_number, c.name AS company_name,
	       m.company_id::text AS company_id, m.contact_name, m.contact_email::text AS contact_email,
	       m.title, m.meeting_date::text AS meeting_date, m.start_time::text AS start_time,
	       m.duration_minutes, m.platform, m.meeting_url, m.assigned_to::text AS assigned_to,
	       u.display_name AS assigned_to_name, m.notes, m.outcome, m.next_action, m.status,
	       m.followup_task_id::text AS followup_task_id, m.created_at, m.updated_at
	FROM crm_meetings m
	JOIN crm_leads l ON l.id=m.lead_id
	JOIN crm_companies c ON c.id=m.company_id
	LEFT JOIN users u ON u.id=m.assigned_to`

func (a *API) loadMeeting(ctx context.Context, id string) (map[string]any, error) {
	return queryOneMap(ctx, a.pool, meetingSelect+` WHERE m.id=$1`, id)
}

func (a *API) handleCRMListMeetings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	where := []string{"1=1"}
	args := []any{}
	if v := strings.TrimSpace(r.URL.Query().Get("lead_id")); v != "" {
		args = append(args, v)
		where = append(where, "m.lead_id::text = $"+itoa(len(args)))
	}
	if v := strings.TrimSpace(r.URL.Query().Get("status")); v != "" {
		args = append(args, v)
		where = append(where, "m.status = $"+itoa(len(args)))
	}
	if v := strings.TrimSpace(r.URL.Query().Get("from")); v != "" {
		args = append(args, v)
		where = append(where, "m.meeting_date >= $"+itoa(len(args))+"::date")
	}
	if v := strings.TrimSpace(r.URL.Query().Get("to")); v != "" {
		args = append(args, v)
		where = append(where, "m.meeting_date <= $"+itoa(len(args))+"::date")
	}
	rows, err := queryMaps(r.Context(), a.pool, meetingSelect+` WHERE `+strings.Join(where, " AND ")+
		` ORDER BY m.meeting_date DESC, m.start_time DESC LIMIT 300`, args...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handleCRMCreateMeeting(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		LeadID          string  `json:"lead_id"`
		Title           string  `json:"title"`
		ContactName     string  `json:"contact_name"`
		ContactEmail    string  `json:"contact_email"`
		MeetingDate     string  `json:"meeting_date"`
		StartTime       string  `json:"start_time"`
		DurationMinutes int     `json:"duration_minutes"`
		Platform        string  `json:"platform"`
		MeetingURL      string  `json:"meeting_url"`
		AssignedTo      *string `json:"assigned_to"`
		Notes           string  `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if !validUUIDOrEmpty(req.LeadID) || req.LeadID == "" {
		a.fail(w, r, invalid("lead_id", "REQUIRED", "Lead is required."))
		return
	}
	date, err := time.Parse("2006-01-02", strings.TrimSpace(req.MeetingDate))
	if err != nil {
		a.fail(w, r, invalid("meeting_date", "INVALID", "Meeting date must be YYYY-MM-DD."))
		return
	}
	startTime, err := time.Parse("15:04", strings.TrimSpace(req.StartTime))
	if err != nil {
		if t2, err2 := time.Parse("15:04:05", strings.TrimSpace(req.StartTime)); err2 == nil {
			startTime = t2
		} else {
			a.fail(w, r, invalid("start_time", "INVALID", "Start time must be HH:MM."))
			return
		}
	}
	if req.DurationMinutes == 0 {
		req.DurationMinutes = 30
	}
	if req.DurationMinutes < 5 || req.DurationMinutes > 720 {
		a.fail(w, r, invalid("duration_minutes", "INVALID", "Duration must be between 5 and 720 minutes."))
		return
	}
	if req.Title == "" {
		req.Title = "Sewio product demo"
	}
	if req.ContactEmail != "" && !crm.ValidEmail(req.ContactEmail) {
		a.fail(w, r, invalid("contact_email", "INVALID", "Contact email is invalid."))
		return
	}
	if req.AssignedTo != nil && !validUUIDOrEmpty(*req.AssignedTo) {
		a.fail(w, r, invalid("assigned_to", "INVALID", "Assigned user is invalid."))
		return
	}
	if req.AssignedTo == nil || strings.TrimSpace(*req.AssignedTo) == "" {
		req.AssignedTo = &p.User.ID
	}
	var meetingID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var companyID, currentStatus string
		var contactName, contactEmail *string
		err := tx.QueryRow(r.Context(), `
			SELECT l.company_id::text, l.status_code, l.contact_name, l.email::text
			FROM crm_leads l WHERE l.id=$1 AND l.merged_into_id IS NULL FOR UPDATE`, req.LeadID).
			Scan(&companyID, &currentStatus, &contactName, &contactEmail)
		if err != nil {
			if err == pgx.ErrNoRows {
				return invalid("lead_id", "NOT_FOUND", "Lead does not exist.")
			}
			return err
		}
		cn := strings.TrimSpace(req.ContactName)
		if cn == "" && contactName != nil {
			cn = *contactName
		}
		ce := crm.NormalizeEmail(req.ContactEmail)
		if ce == "" && contactEmail != nil {
			ce = *contactEmail
		}
		err = tx.QueryRow(r.Context(), `
			INSERT INTO crm_meetings
				(lead_id, company_id, contact_name, contact_email, title, meeting_date, start_time,
				 duration_minutes, platform, meeting_url, assigned_to, notes, created_by)
			VALUES ($1,$2,$3,$4::citext,$5,$6::date,$7::time,$8,$9,$10,$11,$12,$13) RETURNING id::text`,
			req.LeadID, companyID, nullableString(cn), nullableString(ce), strings.TrimSpace(req.Title),
			date.Format("2006-01-02"), startTime.Format("15:04"), req.DurationMinutes,
			nullableString(req.Platform), nullableString(req.MeetingURL), *req.AssignedTo,
			nullableString(req.Notes), p.User.ID).Scan(&meetingID)
		if err != nil {
			return err
		}
		// Pause active sequences while a meeting is scheduled.
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_campaign_recipients SET status='paused', stop_reason='meeting_scheduled', updated_at=now()
			WHERE lead_id=$1 AND status IN ('active','pending')`, req.LeadID); err != nil {
			return err
		}
		var stageTerminal bool
		_ = tx.QueryRow(r.Context(), `SELECT is_terminal FROM crm_pipeline_stages WHERE code=$1`, currentStatus).Scan(&stageTerminal)
		alreadyAdvanced := map[string]bool{
			"meeting_scheduled": true, "demo_completed": true, "trial_offered": true,
			"negotiation": true, "converted": true, "not_interested": true, "unresponsive": true, "lost": true,
		}
		if !stageTerminal && !alreadyAdvanced[currentStatus] {
			if err := transitionLeadStatusTx(r.Context(), tx, p.User.ID, req.LeadID, "meeting_scheduled", "Meeting scheduled"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
			VALUES ($1,'meeting',$2,$3,$4,$5)`,
			req.LeadID, "Meeting scheduled: "+strings.TrimSpace(req.Title), nullableString(req.Notes),
			map[string]any{"meeting_id": meetingID, "meeting_date": date.Format("2006-01-02"), "start_time": startTime.Format("15:04")}, p.User.ID); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.meeting_created", "crm_meeting", meetingID, nil, req, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := a.loadMeeting(r.Context(), meetingID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, row, nil)
}

func (a *API) handleCRMUpdateMeeting(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Title           *string `json:"title"`
		ContactName     *string `json:"contact_name"`
		ContactEmail    *string `json:"contact_email"`
		MeetingDate     *string `json:"meeting_date"`
		StartTime       *string `json:"start_time"`
		DurationMinutes *int    `json:"duration_minutes"`
		Platform        *string `json:"platform"`
		MeetingURL      *string `json:"meeting_url"`
		AssignedTo      *string `json:"assigned_to"`
		Notes           *string `json:"notes"`
		Status          *string `json:"status"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Status != nil && *req.Status != "scheduled" && *req.Status != "cancelled" {
		a.fail(w, r, invalid("status", "INVALID", "Status must be scheduled or cancelled."))
		return
	}
	if req.DurationMinutes != nil && (*req.DurationMinutes < 5 || *req.DurationMinutes > 720) {
		a.fail(w, r, invalid("duration_minutes", "INVALID", "Duration must be between 5 and 720 minutes."))
		return
	}
	if req.ContactEmail != nil && *req.ContactEmail != "" && !crm.ValidEmail(*req.ContactEmail) {
		a.fail(w, r, invalid("contact_email", "INVALID", "Contact email is invalid."))
		return
	}
	if req.AssignedTo != nil && !validUUIDOrEmpty(*req.AssignedTo) {
		a.fail(w, r, invalid("assigned_to", "INVALID", "Assigned user is invalid."))
		return
	}
	var dateStr, timeStr *string
	if req.MeetingDate != nil {
		t, err := time.Parse("2006-01-02", strings.TrimSpace(*req.MeetingDate))
		if err != nil {
			a.fail(w, r, invalid("meeting_date", "INVALID", "Meeting date must be YYYY-MM-DD."))
			return
		}
		s := t.Format("2006-01-02")
		dateStr = &s
	}
	if req.StartTime != nil {
		t, err := time.Parse("15:04", strings.TrimSpace(*req.StartTime))
		if err != nil {
			if t2, e2 := time.Parse("15:04:05", strings.TrimSpace(*req.StartTime)); e2 == nil {
				t = t2
			} else {
				a.fail(w, r, invalid("start_time", "INVALID", "Start time must be HH:MM."))
				return
			}
		}
		s := t.Format("15:04")
		timeStr = &s
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		before, err := queryOneMap(r.Context(), tx, meetingSelect+` WHERE m.id=$1 FOR UPDATE OF m`, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_meetings SET
				title=COALESCE(NULLIF($2,''), title),
				contact_name=COALESCE($3, contact_name),
				contact_email=CASE WHEN $4::boolean THEN NULLIF($5,'')::citext ELSE contact_email END,
				meeting_date=COALESCE($6::date, meeting_date),
				start_time=COALESCE($7::time, start_time),
				duration_minutes=COALESCE($8, duration_minutes),
				platform=COALESCE($9, platform), meeting_url=COALESCE($10, meeting_url),
				assigned_to=CASE WHEN $11::boolean THEN NULLIF($12,'')::uuid ELSE assigned_to END,
				notes=COALESCE($13, notes), status=COALESCE($14, status), updated_at=now()
			WHERE id=$1`,
			id, strings.TrimSpace(valueOrEmpty(req.Title)), req.ContactName,
			req.ContactEmail != nil, strings.TrimSpace(valueOrEmpty(req.ContactEmail)),
			dateStr, timeStr, req.DurationMinutes, req.Platform, req.MeetingURL,
			req.AssignedTo != nil, strings.TrimSpace(valueOrEmpty(req.AssignedTo)),
			req.Notes, req.Status); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.meeting_updated", "crm_meeting", id, before, req, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := a.loadMeeting(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, row, nil)
}

func (a *API) handleCRMCompleteMeeting(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Outcome            string  `json:"outcome"`
		Notes              string  `json:"notes"`
		NextAction         string  `json:"next_action"`
		CreateFollowUp     *bool   `json:"create_follow_up"`
		FollowUpType       string  `json:"follow_up_type"`
		FollowUpTitle      string  `json:"follow_up_title"`
		FollowUpDueAt      string  `json:"follow_up_due_at"`
		FollowUpAssignedTo *string `json:"follow_up_assigned_to"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	validOutcomes := map[string]bool{"interested": true, "needs_more_information": true, "trial_requested": true, "offer_requested": true, "not_interested": true, "reschedule": true}
	if !validOutcomes[req.Outcome] {
		a.fail(w, r, invalid("outcome", "INVALID", "Meeting outcome is not supported."))
		return
	}
	followUpDue, err := parseTimePtr(req.FollowUpDueAt)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if req.FollowUpAssignedTo != nil && !validUUIDOrEmpty(*req.FollowUpAssignedTo) {
		a.fail(w, r, invalid("follow_up_assigned_to", "INVALID", "Assigned user is invalid."))
		return
	}
	if req.FollowUpType == "" {
		req.FollowUpType = "phone_call"
	}
	validTypes := map[string]bool{"email": true, "phone_call": true, "whatsapp": true, "product_demo": true, "in_person_meeting": true, "internal_research": true, "commercial_discussion": true}
	if !validTypes[req.FollowUpType] {
		a.fail(w, r, invalid("follow_up_type", "INVALID", "Follow-up type is not supported."))
		return
	}
	shouldCreate := req.Outcome != "not_interested"
	if req.CreateFollowUp != nil {
		shouldCreate = *req.CreateFollowUp
	}
	var followUpID *string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var leadID, assignedTo, status string
		var meetingTitle string
		if err := tx.QueryRow(r.Context(), `
			SELECT lead_id::text, COALESCE(assigned_to::text,''), status, title
			FROM crm_meetings WHERE id=$1 FOR UPDATE`, id).Scan(&leadID, &assignedTo, &status, &meetingTitle); err != nil {
			if err == pgx.ErrNoRows {
				return errNotFound
			}
			return err
		}
		if status == "completed" {
			return invalid("meeting", "ALREADY_COMPLETED", "Meeting is already completed.")
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_meetings SET status='completed', outcome=$2, notes=COALESCE($3, notes),
			       next_action=COALESCE($4, next_action), updated_at=now() WHERE id=$1`,
			id, req.Outcome, nullableString(req.Notes), nullableString(req.NextAction)); err != nil {
			return err
		}
		if shouldCreate {
			dueAt := followUpDue
			if dueAt == nil {
				days := 2
				switch req.Outcome {
				case "reschedule":
					days = 3
				case "trial_requested", "offer_requested":
					days = 1
				}
				d := time.Now().AddDate(0, 0, days)
				dueAt = &d
			}
			assignee := assignedTo
			if req.FollowUpAssignedTo != nil && strings.TrimSpace(*req.FollowUpAssignedTo) != "" {
				assignee = strings.TrimSpace(*req.FollowUpAssignedTo)
			}
			if assignee == "" {
				assignee = p.User.ID
			}
			title := strings.TrimSpace(req.FollowUpTitle)
			if title == "" {
				title = "Follow up after meeting: " + strings.ReplaceAll(req.Outcome, "_", " ")
			}
			var fid string
			if err := tx.QueryRow(r.Context(), `
				INSERT INTO crm_follow_up_tasks (lead_id, type, title, notes, assigned_to, due_at, created_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id::text`,
				leadID, req.FollowUpType, title, nullableString(req.NextAction), assignee, *dueAt, p.User.ID).Scan(&fid); err != nil {
				return err
			}
			followUpID = &fid
			if err := refreshLeadNextFollowUp(r.Context(), tx, leadID); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `UPDATE crm_meetings SET followup_task_id=$2 WHERE id=$1`, id, fid); err != nil {
				return err
			}
		}
		switch req.Outcome {
		case "not_interested":
			if err := transitionLeadStatusTx(r.Context(), tx, p.User.ID, leadID, "not_interested", "Meeting outcome: not interested"); err != nil {
				return err
			}
		case "interested", "needs_more_information", "trial_requested", "offer_requested":
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_leads SET milestones = milestones || jsonb_build_object('demo_completed',
				    COALESCE(milestones->>'demo_completed', to_char(now() AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')))
				WHERE id=$1`, leadID); err != nil {
				return err
			}
			if err := transitionLeadStatusTx(r.Context(), tx, p.User.ID, leadID, "demo_completed", "Meeting outcome: "+req.Outcome); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
			VALUES ($1,'meeting',$2,$3,$4,$5)`,
			leadID, "Meeting completed: "+meetingTitle, nullableString(req.Notes),
			map[string]any{"meeting_id": id, "outcome": req.Outcome, "next_action": req.NextAction, "followup_task_id": followUpID}, p.User.ID); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.meeting_completed", "crm_meeting", id, nil, req, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	meeting, err := a.loadMeeting(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := map[string]any{"meeting": meeting}
	if followUpID != nil {
		if fu, err := a.loadFollowUp(r.Context(), *followUpID); err == nil {
			out["follow_up"] = fu
		}
	}
	writeData(w, http.StatusOK, out, nil)
}

// ---------------------------------------------------------------------------
// Offers
// ---------------------------------------------------------------------------

const offerSelect = `
	SELECT o.id::text AS id, o.lead_id::text AS lead_id, o.company_id::text AS company_id,
	       l.lead_number, c.name AS company_name, o.offer_name, o.plan_code, o.plan_name,
	       o.original_price::float8 AS original_price, o.offered_price::float8 AS offered_price,
	       o.discount_percentage::float8 AS discount_percentage, o.discount_amount::float8 AS discount_amount,
	       o.billing_frequency, o.trial_duration_days, o.user_count, o.branch_count,
	       o.additional_modules, o.custom_development, o.valid_until::text AS valid_until,
	       o.commercial_notes, o.status, o.created_at, o.updated_at, o.sent_at, o.accepted_at
	FROM crm_offers o
	JOIN crm_leads l ON l.id=o.lead_id
	JOIN crm_companies c ON c.id=o.company_id`

func (a *API) loadOffer(ctx context.Context, id string) (map[string]any, error) {
	return queryOneMap(ctx, a.pool, offerSelect+` WHERE o.id=$1`, id)
}

func (a *API) handleCRMListOffers(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	where := []string{"1=1"}
	args := []any{}
	if v := strings.TrimSpace(r.URL.Query().Get("lead_id")); v != "" {
		args = append(args, v)
		where = append(where, "o.lead_id::text = $"+itoa(len(args)))
	}
	if v := strings.TrimSpace(r.URL.Query().Get("status")); v != "" {
		args = append(args, v)
		where = append(where, "o.status = $"+itoa(len(args)))
	}
	if v := strings.TrimSpace(r.URL.Query().Get("q")); v != "" {
		args = append(args, "%"+strings.ToLower(v)+"%")
		p := "$" + itoa(len(args))
		where = append(where, "(lower(o.offer_name) LIKE "+p+" OR lower(c.name) LIKE "+p+")")
	}
	rows, err := queryMaps(r.Context(), a.pool, offerSelect+` WHERE `+strings.Join(where, " AND ")+
		` ORDER BY o.created_at DESC LIMIT 200`, args...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func (a *API) handleCRMCreateOffer(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		LeadID             string   `json:"lead_id"`
		OfferName          string   `json:"offer_name"`
		PlanCode           string   `json:"plan_code"`
		PlanName           string   `json:"plan_name"`
		OriginalPrice      float64  `json:"original_price"`
		OfferedPrice       float64  `json:"offered_price"`
		DiscountPercentage *float64 `json:"discount_percentage"`
		DiscountAmount     *float64 `json:"discount_amount"`
		BillingFrequency   string   `json:"billing_frequency"`
		TrialDurationDays  int      `json:"trial_duration_days"`
		UserCount          *int     `json:"user_count"`
		BranchCount        *int     `json:"branch_count"`
		AdditionalModules  []string `json:"additional_modules"`
		CustomDevelopment  string   `json:"custom_development"`
		ValidUntil         string   `json:"valid_until"`
		CommercialNotes    string   `json:"commercial_notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if !validUUIDOrEmpty(req.LeadID) || req.LeadID == "" {
		a.fail(w, r, invalid("lead_id", "REQUIRED", "Lead is required."))
		return
	}
	if strings.TrimSpace(req.OfferName) == "" {
		a.fail(w, r, invalid("offer_name", "REQUIRED", "Offer name is required."))
		return
	}
	if req.OriginalPrice < 0 || req.OfferedPrice < 0 {
		a.fail(w, r, invalid("offered_price", "INVALID", "Prices cannot be negative."))
		return
	}
	if req.TrialDurationDays < 0 || req.TrialDurationDays > 365 {
		a.fail(w, r, invalid("trial_duration_days", "INVALID", "Trial duration must be between 0 and 365 days."))
		return
	}
	if req.BillingFrequency == "" {
		req.BillingFrequency = "monthly"
	}
	discountAmount := round2(req.OriginalPrice - req.OfferedPrice)
	if discountAmount < 0 {
		discountAmount = 0
	}
	if req.DiscountAmount != nil {
		discountAmount = round2(*req.DiscountAmount)
	}
	discountPct := 0.0
	if req.OriginalPrice > 0 {
		discountPct = round2(discountAmount / req.OriginalPrice * 100)
	}
	if req.DiscountPercentage != nil {
		discountPct = round2(*req.DiscountPercentage)
	}
	if discountAmount < 0 || discountPct < 0 || discountPct > 100 {
		a.fail(w, r, invalid("discount_percentage", "INVALID", "Discount must be between 0 and 100 percent."))
		return
	}
	var validUntil *string
	if strings.TrimSpace(req.ValidUntil) != "" {
		t, err := time.Parse("2006-01-02", strings.TrimSpace(req.ValidUntil))
		if err != nil {
			a.fail(w, r, invalid("valid_until", "INVALID", "Offer validity date must be YYYY-MM-DD."))
			return
		}
		s := t.Format("2006-01-02")
		validUntil = &s
	}
	if req.AdditionalModules == nil {
		req.AdditionalModules = []string{}
	}
	modulesJSON, _ := json.Marshal(req.AdditionalModules)
	var offerID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var companyID string
		if err := tx.QueryRow(r.Context(), `SELECT company_id::text FROM crm_leads WHERE id=$1 AND merged_into_id IS NULL`, req.LeadID).Scan(&companyID); err != nil {
			if err == pgx.ErrNoRows {
				return invalid("lead_id", "NOT_FOUND", "Lead does not exist.")
			}
			return err
		}
		var planName *string
		if strings.TrimSpace(req.PlanCode) != "" {
			var name string
			if err := tx.QueryRow(r.Context(), `SELECT name FROM plans WHERE code=$1`, strings.TrimSpace(req.PlanCode)).Scan(&name); err == nil {
				planName = &name
			} else if req.PlanName == "" {
				return invalid("plan_code", "UNKNOWN_PLAN", "Subscription plan does not exist.")
			}
		}
		if req.PlanName != "" {
			pn := strings.TrimSpace(req.PlanName)
			planName = &pn
		}
		err := tx.QueryRow(r.Context(), `
			INSERT INTO crm_offers
				(lead_id, company_id, offer_name, plan_code, plan_name, original_price, offered_price,
				 discount_percentage, discount_amount, billing_frequency, trial_duration_days, user_count,
				 branch_count, additional_modules, custom_development, valid_until, commercial_notes, status, created_by)
			VALUES ($1,$2,$3,NULLIF($4,''),$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::jsonb,$15,$16::date,$17,'draft',$18)
			RETURNING id::text`,
			req.LeadID, companyID, strings.TrimSpace(req.OfferName), strings.TrimSpace(req.PlanCode), planName,
			req.OriginalPrice, req.OfferedPrice, discountPct, discountAmount, req.BillingFrequency,
			req.TrialDurationDays, req.UserCount, req.BranchCount, string(modulesJSON),
			nullableString(req.CustomDevelopment), validUntil, nullableString(req.CommercialNotes), p.User.ID).Scan(&offerID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
			VALUES ($1,'offer',$2,$3,$4,$5)`,
			req.LeadID, "Offer created: "+strings.TrimSpace(req.OfferName), nullableString(req.CommercialNotes),
			map[string]any{"offer_id": offerID, "offered_price": req.OfferedPrice, "status": "draft"}, p.User.ID); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.offer_created", "crm_offer", offerID, nil, req, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := a.loadOffer(r.Context(), offerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, row, nil)
}

func (a *API) handleCRMUpdateOffer(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		OfferName          *string  `json:"offer_name"`
		PlanCode           *string  `json:"plan_code"`
		PlanName           *string  `json:"plan_name"`
		OriginalPrice      *float64 `json:"original_price"`
		OfferedPrice       *float64 `json:"offered_price"`
		DiscountPercentage *float64 `json:"discount_percentage"`
		DiscountAmount     *float64 `json:"discount_amount"`
		BillingFrequency   *string  `json:"billing_frequency"`
		TrialDurationDays  *int     `json:"trial_duration_days"`
		UserCount          *int     `json:"user_count"`
		BranchCount        *int     `json:"branch_count"`
		AdditionalModules  []string `json:"additional_modules"`
		CustomDevelopment  *string  `json:"custom_development"`
		ValidUntil         *string  `json:"valid_until"`
		CommercialNotes    *string  `json:"commercial_notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.OriginalPrice != nil && *req.OriginalPrice < 0 || req.OfferedPrice != nil && *req.OfferedPrice < 0 {
		a.fail(w, r, invalid("offered_price", "INVALID", "Prices cannot be negative."))
		return
	}
	if req.TrialDurationDays != nil && (*req.TrialDurationDays < 0 || *req.TrialDurationDays > 365) {
		a.fail(w, r, invalid("trial_duration_days", "INVALID", "Trial duration must be between 0 and 365 days."))
		return
	}
	var validUntil *string
	if req.ValidUntil != nil {
		if strings.TrimSpace(*req.ValidUntil) == "" {
			validUntil = nil
		} else {
			t, err := time.Parse("2006-01-02", strings.TrimSpace(*req.ValidUntil))
			if err != nil {
				a.fail(w, r, invalid("valid_until", "INVALID", "Offer validity date must be YYYY-MM-DD."))
				return
			}
			s := t.Format("2006-01-02")
			validUntil = &s
		}
	}
	var modulesJSON any
	if req.AdditionalModules != nil {
		raw, _ := json.Marshal(req.AdditionalModules)
		modulesJSON = string(raw)
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		before, err := queryOneMap(r.Context(), tx, offerSelect+` WHERE o.id=$1 FOR UPDATE OF o`, id)
		if err != nil {
			return err
		}
		orig := asFloat(before["original_price"])
		offered := asFloat(before["offered_price"])
		if req.OriginalPrice != nil {
			orig = *req.OriginalPrice
		}
		if req.OfferedPrice != nil {
			offered = *req.OfferedPrice
		}
		discountAmount := round2(orig - offered)
		if discountAmount < 0 {
			discountAmount = 0
		}
		if req.DiscountAmount != nil {
			discountAmount = round2(*req.DiscountAmount)
		}
		discountPct := 0.0
		if orig > 0 {
			discountPct = round2(discountAmount / orig * 100)
		}
		if req.DiscountPercentage != nil {
			discountPct = round2(*req.DiscountPercentage)
		}
		if discountAmount < 0 || discountPct < 0 || discountPct > 100 {
			return invalid("discount_percentage", "INVALID", "Discount must be between 0 and 100 percent.")
		}
		var planName *string
		if req.PlanName != nil {
			planName = nullableStringPtr(req.PlanName)
		}
		if req.PlanCode != nil && strings.TrimSpace(*req.PlanCode) != "" {
			var name string
			if err := tx.QueryRow(r.Context(), `SELECT name FROM plans WHERE code=$1`, strings.TrimSpace(*req.PlanCode)).Scan(&name); err != nil {
				if err == pgx.ErrNoRows {
					return invalid("plan_code", "UNKNOWN_PLAN", "Subscription plan does not exist.")
				}
				return err
			}
			planName = &name
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_offers SET
				offer_name=COALESCE(NULLIF($2,''), offer_name),
				plan_code=COALESCE($3, plan_code), plan_name=COALESCE($4, plan_name),
				original_price=$5, offered_price=$6, discount_percentage=$7, discount_amount=$8,
				billing_frequency=COALESCE(NULLIF($9,''), billing_frequency),
				trial_duration_days=COALESCE($10, trial_duration_days),
				user_count=COALESCE($11, user_count), branch_count=COALESCE($12, branch_count),
				additional_modules=COALESCE($13::jsonb, additional_modules),
				custom_development=COALESCE($14, custom_development),
				valid_until=CASE WHEN $15::boolean THEN $16::date ELSE valid_until END,
				commercial_notes=COALESCE($17, commercial_notes), updated_at=now()
			WHERE id=$1`,
			id, strings.TrimSpace(valueOrEmpty(req.OfferName)), req.PlanCode, planName,
			orig, offered, discountPct, discountAmount, req.BillingFrequency, req.TrialDurationDays,
			req.UserCount, req.BranchCount, modulesJSON, req.CustomDevelopment,
			req.ValidUntil != nil, validUntil, req.CommercialNotes); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.offer_updated", "crm_offer", id, before, req, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := a.loadOffer(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, row, nil)
}

func asFloat(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case float32:
		return float64(t)
	case int:
		return float64(t)
	case int32:
		return float64(t)
	case int64:
		return float64(t)
	}
	return 0
}

func (a *API) handleCRMSetOfferStatus(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	valid := map[string]bool{"draft": true, "sent": true, "viewed": true, "negotiation": true, "accepted": true, "rejected": true, "expired": true}
	if !valid[req.Status] {
		a.fail(w, r, invalid("status", "INVALID", "Offer status is not supported."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var leadID, current, offerName string
		if err := tx.QueryRow(r.Context(), `SELECT lead_id::text, status, offer_name FROM crm_offers WHERE id=$1 FOR UPDATE`, id).
			Scan(&leadID, &current, &offerName); err != nil {
			if err == pgx.ErrNoRows {
				return errNotFound
			}
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_offers SET status=$2::text,
				sent_at=CASE WHEN $2::text='sent' AND sent_at IS NULL THEN now() ELSE sent_at END,
				accepted_at=CASE WHEN $2::text='accepted' AND accepted_at IS NULL THEN now() ELSE accepted_at END,
				updated_at=now()
			WHERE id=$1`, id, req.Status); err != nil {
			return err
		}
		if req.Status == "accepted" {
			// Acceptance is recorded as a sales milestone only. Subscription and
			// billing state are never changed here; conversion must go through
			// the tenant onboarding/payment workflow.
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_leads SET milestones = milestones || jsonb_build_object('offer_accepted',
				    COALESCE(milestones->>'offer_accepted', to_char(now() AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')))
				WHERE id=$1`, leadID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
			VALUES ($1,'offer',$2,$3,$4,$5)`,
			leadID, "Offer "+offerName+" marked "+req.Status, nullableString(req.Reason),
			map[string]any{"offer_id": id, "from": current, "to": req.Status}, p.User.ID); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.offer_status_changed", "crm_offer", id,
			map[string]any{"status": current}, map[string]any{"status": req.Status}, req.Reason)
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := a.loadOffer(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, row, nil)
}

// ---------------------------------------------------------------------------
// Feature requests (centralised, grouped by normalized feature name)
// ---------------------------------------------------------------------------

const featureSelect = `
	SELECT f.id::text AS id, f.name, f.description, f.business_justification, f.priority,
	       f.estimated_effort, f.current_status, f.available_in_sewio, f.included_in_standard,
	       f.requires_paid_customization, f.created_at, f.updated_at,
	       (SELECT count(DISTINCT lf.lead_id) FROM crm_lead_feature_requests lf WHERE lf.feature_request_id=f.id) AS requesting_customers,
	       (SELECT count(DISTINCT lf.lead_id) FROM crm_lead_feature_requests lf
	          JOIN crm_leads l ON l.id=lf.lead_id WHERE lf.feature_request_id=f.id AND l.converted_at IS NOT NULL) AS converted_customers,
	       (SELECT COALESCE(sum(l.current_lead_score),0) FROM crm_lead_feature_requests lf
	          JOIN crm_leads l ON l.id=lf.lead_id WHERE lf.feature_request_id=f.id AND l.converted_at IS NULL) AS open_pipeline_score
	FROM crm_feature_requests f`

func (a *API) handleCRMListFeatureRequests(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	rows, err := queryMaps(r.Context(), a.pool, featureSelect+`
		WHERE ($1 = '' OR lower(f.name) LIKE '%'||lower($1)||'%')
		  AND ($2 = '' OR f.current_status = $2)
		ORDER BY requesting_customers DESC, open_pipeline_score DESC, f.name LIMIT 300`, q, status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

type featureInput struct {
	Name                      *string `json:"name"`
	Description               *string `json:"description"`
	BusinessJustification     *string `json:"business_justification"`
	Priority                  *string `json:"priority"`
	EstimatedEffort           *string `json:"estimated_effort"`
	CurrentStatus             *string `json:"current_status"`
	AvailableInSewio          *bool   `json:"available_in_sewio"`
	IncludedInStandard        *bool   `json:"included_in_standard"`
	RequiresPaidCustomization *bool   `json:"requires_paid_customization"`
}

func validateFeatureInput(in *featureInput, requireName bool) error {
	if requireName {
		if in.Name == nil || strings.TrimSpace(*in.Name) == "" {
			return invalid("name", "REQUIRED", "Feature name is required.")
		}
	}
	if in.Priority != nil {
		switch *in.Priority {
		case "low", "medium", "high", "urgent":
		default:
			return invalid("priority", "INVALID", "Priority must be low, medium, high or urgent.")
		}
	}
	if in.CurrentStatus != nil {
		switch *in.CurrentStatus {
		case "requested", "under_evaluation", "planned", "in_development", "available", "rejected":
		default:
			return invalid("current_status", "INVALID", "Feature request status is not supported.")
		}
	}
	return nil
}

func (a *API) handleCRMCreateFeatureRequest(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var in featureInput
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := validateFeatureInput(&in, true); err != nil {
		a.fail(w, r, err)
		return
	}
	priority := "medium"
	if in.Priority != nil {
		priority = *in.Priority
	}
	status := "requested"
	if in.CurrentStatus != nil {
		status = *in.CurrentStatus
	}
	var featureID string
	var created bool
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var existingID string
		err := tx.QueryRow(r.Context(), `
			SELECT id::text FROM crm_feature_requests WHERE normalized_name=$1 FOR UPDATE`,
			crm.NormalizeFeatureName(*in.Name)).Scan(&existingID)
		if err == nil {
			featureID = existingID
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_feature_requests SET
					description=COALESCE($2, description),
					business_justification=COALESCE($3, business_justification),
					priority=COALESCE($4, priority),
					estimated_effort=COALESCE($5, estimated_effort),
					current_status=COALESCE($6, current_status),
					available_in_sewio=COALESCE($7, available_in_sewio),
					included_in_standard=COALESCE($8, included_in_standard),
					requires_paid_customization=COALESCE($9, requires_paid_customization),
					updated_at=now()
				WHERE id=$1`,
				existingID, nullableStringPtr(in.Description), nullableStringPtr(in.BusinessJustification),
				nullableStringPtr(in.Priority), nullableStringPtr(in.EstimatedEffort),
				nullableStringPtr(in.CurrentStatus), in.AvailableInSewio, in.IncludedInStandard,
				in.RequiresPaidCustomization); err != nil {
				return err
			}
		} else if err == pgx.ErrNoRows {
			created = true
			if err := tx.QueryRow(r.Context(), `
				INSERT INTO crm_feature_requests
					(name, normalized_name, description, business_justification, priority, estimated_effort,
					 current_status, available_in_sewio, included_in_standard, requires_paid_customization, created_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,COALESCE($8,FALSE),COALESCE($9,FALSE),COALESCE($10,FALSE),$11)
				RETURNING id::text`,
				strings.TrimSpace(*in.Name), crm.NormalizeFeatureName(*in.Name), nullableStringPtr(in.Description),
				nullableStringPtr(in.BusinessJustification), priority, nullableStringPtr(in.EstimatedEffort),
				status, in.AvailableInSewio, in.IncludedInStandard, in.RequiresPaidCustomization, p.User.ID).Scan(&featureID); err != nil {
				return err
			}
		} else {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.feature_request_saved", "crm_feature_request", featureID, nil, in, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := queryOneMap(r.Context(), a.pool, featureSelect+` WHERE f.id=$1`, featureID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row["created"] = created
	if created {
		writeData(w, http.StatusCreated, row, nil)
		return
	}
	writeData(w, http.StatusOK, row, nil)
}

func (a *API) handleCRMUpdateFeatureRequest(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var in featureInput
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := validateFeatureInput(&in, false); err != nil {
		a.fail(w, r, err)
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		before, err := queryOneMap(r.Context(), tx, featureSelect+` WHERE f.id=$1 FOR UPDATE OF f`, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_feature_requests SET
				description=COALESCE($2, description),
				business_justification=COALESCE($3, business_justification),
				priority=COALESCE($4, priority),
				estimated_effort=COALESCE($5, estimated_effort),
				current_status=COALESCE($6, current_status),
				available_in_sewio=COALESCE($7, available_in_sewio),
				included_in_standard=COALESCE($8, included_in_standard),
				requires_paid_customization=COALESCE($9, requires_paid_customization),
				updated_at=now()
			WHERE id=$1`,
			id, nullableStringPtr(in.Description), nullableStringPtr(in.BusinessJustification),
			nullableStringPtr(in.Priority), nullableStringPtr(in.EstimatedEffort),
			nullableStringPtr(in.CurrentStatus), in.AvailableInSewio, in.IncludedInStandard,
			in.RequiresPaidCustomization); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.feature_request_updated", "crm_feature_request", id, before, in, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := queryOneMap(r.Context(), a.pool, featureSelect+` WHERE f.id=$1`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, row, nil)
}

func (a *API) handleCRMAddLeadFeatureRequest(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	leadID := r.PathValue("id")
	var req struct {
		FeatureRequestID      string `json:"feature_request_id"`
		Name                  string `json:"name"`
		Description           string `json:"description"`
		BusinessJustification string `json:"business_justification"`
		Priority              string `json:"priority"`
		EstimatedEffort       string `json:"estimated_effort"`
		CurrentStatus         string `json:"current_status"`
		AvailableInSewio      *bool  `json:"available_in_sewio"`
		IncludedInStandard    *bool  `json:"included_in_standard"`
		RequiresCustomization *bool  `json:"requires_paid_customization"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	priority := req.Priority
	if priority == "" {
		priority = "medium"
	}
	validPriority := map[string]bool{"low": true, "medium": true, "high": true, "urgent": true}
	if !validPriority[priority] {
		a.fail(w, r, invalid("priority", "INVALID", "Priority must be low, medium, high or urgent."))
		return
	}
	status := req.CurrentStatus
	if status == "" {
		status = "requested"
	}
	if status != "requested" && status != "under_evaluation" && status != "planned" && status != "in_development" && status != "available" && status != "rejected" {
		a.fail(w, r, invalid("current_status", "INVALID", "Feature request status is not supported."))
		return
	}
	if !validUUIDOrEmpty(req.FeatureRequestID) {
		a.fail(w, r, invalid("feature_request_id", "INVALID", "Feature request is invalid."))
		return
	}
	var featureID, featureName string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM crm_leads WHERE id=$1 AND merged_into_id IS NULL)`, leadID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errNotFound
		}
		if req.FeatureRequestID != "" {
			if err := tx.QueryRow(r.Context(), `SELECT id::text, name FROM crm_feature_requests WHERE id=$1`, req.FeatureRequestID).Scan(&featureID, &featureName); err != nil {
				if err == pgx.ErrNoRows {
					return invalid("feature_request_id", "NOT_FOUND", "Feature request does not exist.")
				}
				return err
			}
		} else {
			name := strings.TrimSpace(req.Name)
			if name == "" {
				return invalid("name", "REQUIRED", "Feature name is required.")
			}
			norm := crm.NormalizeFeatureName(name)
			err := tx.QueryRow(r.Context(), `SELECT id::text, name FROM crm_feature_requests WHERE normalized_name=$1`, norm).Scan(&featureID, &featureName)
			if err == pgx.ErrNoRows {
				if err := tx.QueryRow(r.Context(), `
					INSERT INTO crm_feature_requests
						(name, normalized_name, description, business_justification, priority, estimated_effort,
						 current_status, available_in_sewio, included_in_standard, requires_paid_customization, created_by)
					VALUES ($1,$2,$3,$4,$5,$6,$7,COALESCE($8,FALSE),COALESCE($9,FALSE),COALESCE($10,FALSE),$11)
					RETURNING id::text`,
					name, norm, nullableString(req.Description), nullableString(req.BusinessJustification),
					priority, nullableString(req.EstimatedEffort), status,
					req.AvailableInSewio, req.IncludedInStandard, req.RequiresCustomization, p.User.ID).Scan(&featureID); err != nil {
					return err
				}
				featureName = name
			} else if err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_feature_requests
				(lead_id, feature_request_id, description, business_justification, priority, created_by)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (lead_id, feature_request_id) DO UPDATE SET
				description=COALESCE(EXCLUDED.description, crm_lead_feature_requests.description),
				business_justification=COALESCE(EXCLUDED.business_justification, crm_lead_feature_requests.business_justification),
				priority=EXCLUDED.priority`,
			leadID, featureID, nullableString(req.Description), nullableString(req.BusinessJustification), priority, p.User.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
			VALUES ($1,'note',$2,$3,$4,$5)`,
			leadID, "Feature requested: "+featureName, nullableString(req.BusinessJustification),
			map[string]any{"feature_request_id": featureID, "priority": priority}, p.User.ID); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.lead_feature_request_added", "crm_lead", leadID, nil,
			map[string]any{"feature_request_id": featureID, "name": featureName, "priority": priority}, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	detail, err := a.loadCRMLead(r.Context(), leadID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, detail, nil)
}

func (a *API) handleCRMRemoveLeadFeatureRequest(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	leadID := r.PathValue("id")
	linkID := r.PathValue("linkID")
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM crm_lead_feature_requests WHERE id=$1 AND lead_id=$2`, linkID, leadID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	_ = crmAudit(r.Context(), a.pool, p, "crm.lead_feature_request_removed", "crm_lead", leadID, nil, map[string]any{"link_id": linkID}, "")
	detail, err := a.loadCRMLead(r.Context(), leadID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, detail, nil)
}
