package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

type supportMessage struct {
	ID           string    `json:"id"`
	AuthorUserID *string   `json:"author_user_id,omitempty"`
	AuthorName   string    `json:"author_name"`
	AuthorRole   string    `json:"author_role"`
	Body         string    `json:"body"`
	CreatedAt    time.Time `json:"created_at"`
}

type supportTicket struct {
	ID                 string           `json:"id"`
	TicketNumber       string           `json:"ticket_number"`
	Subject            string           `json:"subject"`
	Description        string           `json:"description"`
	Category           string           `json:"category"`
	Priority           string           `json:"priority"`
	Status             string           `json:"status"`
	CreatedBy          *string          `json:"created_by,omitempty"`
	CreatedName        *string          `json:"created_by_name,omitempty"`
	AssignedTo         *string          `json:"assigned_to,omitempty"`
	AssignedName       *string          `json:"assigned_to_name,omitempty"`
	LastReplyAt        *time.Time       `json:"last_reply_at,omitempty"`
	ClosedAt           *time.Time       `json:"closed_at,omitempty"`
	FirstResponseDueAt *time.Time       `json:"first_response_due_at,omitempty"`
	ResolutionDueAt    *time.Time       `json:"resolution_due_at,omitempty"`
	FirstResponseAt    *time.Time       `json:"first_response_at,omitempty"`
	ResolvedAt         *time.Time       `json:"resolved_at,omitempty"`
	SLAState           string           `json:"sla_state"`
	ResponseBreached   bool             `json:"response_breached"`
	ResolutionBreached bool             `json:"resolution_breached"`
	CreatedAt          time.Time        `json:"created_at"`
	UpdatedAt          time.Time        `json:"updated_at"`
	MessageCount       int              `json:"message_count"`
	Messages           []supportMessage `json:"messages,omitempty"`
}

const supportTicketSelect = `
	SELECT st.id, st.ticket_number, st.subject, st.description, st.category, st.priority, st.status,
	       st.created_by::text, cu.display_name, st.assigned_to::text, au.display_name,
	       st.last_reply_at, st.closed_at, st.first_response_due_at, st.resolution_due_at,
	       st.first_response_at, st.resolved_at, st.created_at, st.updated_at,
	       (SELECT count(*) FROM support_ticket_messages m WHERE m.tenant_id=st.tenant_id AND m.ticket_id=st.id)
	FROM support_tickets st
	LEFT JOIN users cu ON cu.id = st.created_by
	LEFT JOIN users au ON au.id = st.assigned_to`

func scanSupportTicket(row rowScanner) (supportTicket, error) {
	var t supportTicket
	err := row.Scan(&t.ID, &t.TicketNumber, &t.Subject, &t.Description, &t.Category, &t.Priority,
		&t.Status, &t.CreatedBy, &t.CreatedName, &t.AssignedTo, &t.AssignedName,
		&t.LastReplyAt, &t.ClosedAt, &t.FirstResponseDueAt, &t.ResolutionDueAt,
		&t.FirstResponseAt, &t.ResolvedAt, &t.CreatedAt, &t.UpdatedAt, &t.MessageCount)
	if err == nil {
		applySupportSLA(&t)
	}
	return t, err
}

func applySupportSLA(t *supportTicket) {
	now := time.Now()
	resolved := t.Status == "resolved" || t.Status == "closed"
	if t.FirstResponseDueAt != nil {
		if t.FirstResponseAt != nil {
			t.ResponseBreached = t.FirstResponseAt.After(*t.FirstResponseDueAt)
		} else if !resolved && now.After(*t.FirstResponseDueAt) {
			t.ResponseBreached = true
		}
	}
	if t.ResolutionDueAt != nil {
		if t.ResolvedAt != nil {
			t.ResolutionBreached = t.ResolvedAt.After(*t.ResolutionDueAt)
		} else if resolved && t.ClosedAt != nil {
			t.ResolutionBreached = t.ClosedAt.After(*t.ResolutionDueAt)
		} else if !resolved && now.After(*t.ResolutionDueAt) {
			t.ResolutionBreached = true
		}
	}
	if resolved {
		if t.ResponseBreached || t.ResolutionBreached {
			t.SLAState = "breached"
		} else {
			t.SLAState = "met"
		}
		return
	}
	if t.ResponseBreached || t.ResolutionBreached {
		t.SLAState = "breached"
		return
	}
	atRisk := false
	if t.FirstResponseAt == nil && t.FirstResponseDueAt != nil {
		window := t.FirstResponseDueAt.Sub(t.CreatedAt)
		if window > 0 && now.After(t.FirstResponseDueAt.Add(-window/4)) {
			atRisk = true
		}
	}
	if t.ResolutionDueAt != nil {
		window := t.ResolutionDueAt.Sub(t.CreatedAt)
		if window > 0 && now.After(t.ResolutionDueAt.Add(-window/5)) {
			atRisk = true
		}
	}
	if atRisk {
		t.SLAState = "at_risk"
	} else {
		t.SLAState = "on_track"
	}
}

func (a *API) loadSupportMessages(r *http.Request, tenantID, ticketID string) ([]supportMessage, error) {
	rows, err := a.pool.Query(r.Context(), `
		SELECT m.id, m.author_user_id::text, COALESCE(u.display_name,''), m.author_role, m.body, m.created_at
		FROM support_ticket_messages m
		LEFT JOIN users u ON u.id = m.author_user_id
		WHERE m.tenant_id=$1 AND m.ticket_id=$2
		ORDER BY m.created_at`, tenantID, ticketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []supportMessage{}
	for rows.Next() {
		var m supportMessage
		if err := rows.Scan(&m.ID, &m.AuthorUserID, &m.AuthorName, &m.AuthorRole, &m.Body, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func validTicketCategory(v string) bool {
	switch v {
	case "general", "billing", "bug", "feature", "data", "onboarding":
		return true
	}
	return false
}

func validTicketPriority(v string) bool {
	switch v {
	case "low", "normal", "high", "urgent":
		return true
	}
	return false
}

func validTicketStatus(v string) bool {
	switch v {
	case "open", "pending", "resolved", "closed":
		return true
	}
	return false
}

func (a *API) handleListSupportTickets(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "support.view") {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status != "" && !validTicketStatus(status) {
		a.fail(w, r, invalid("status", "INVALID", "Unknown ticket status."))
		return
	}
	rows, err := a.pool.Query(r.Context(), supportTicketSelect+`
		WHERE st.tenant_id=$1 AND ($2='' OR st.status=$2)
		ORDER BY st.updated_at DESC LIMIT 200`, p.ActiveTenant.ID, status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []supportTicket{}
	for rows.Next() {
		t, err := scanSupportTicket(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, t)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateSupportTicket(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "support.create") {
		return
	}
	var req struct {
		Subject     string `json:"subject"`
		Description string `json:"description"`
		Category    string `json:"category"`
		Priority    string `json:"priority"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Subject = strings.TrimSpace(req.Subject)
	req.Description = strings.TrimSpace(req.Description)
	if req.Category == "" {
		req.Category = "general"
	}
	if req.Priority == "" {
		req.Priority = "normal"
	}
	if len(req.Subject) < 3 || len(req.Subject) > 200 {
		a.fail(w, r, invalid("subject", "OUT_OF_RANGE", "Subject must be between 3 and 200 characters."))
		return
	}
	if len(req.Description) < 10 {
		a.fail(w, r, invalid("description", "TOO_SHORT", "Describe the issue in at least 10 characters."))
		return
	}
	if !validTicketCategory(req.Category) || !validTicketPriority(req.Priority) {
		a.fail(w, r, invalid("category", "INVALID", "Unknown ticket category or priority."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var ticketID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "support_ticket", "TKT-", 5)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO support_tickets
				(tenant_id, ticket_number, subject, description, category, priority, created_by,
				 first_response_due_at, resolution_due_at)
			SELECT $1::uuid,$2::varchar,$3::text,$4::text,$5::varchar,$6::varchar,$7::uuid,
			       now() + make_interval(hours => sla.first_response_hours),
			       now() + make_interval(hours => sla.resolution_hours)
			FROM support_sla_policies sla WHERE sla.priority=$6::varchar AND sla.enabled
			RETURNING id`,
			tenantID, number, req.Subject, req.Description, req.Category, req.Priority,
			p.User.ID).Scan(&ticketID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'support.ticket.created','support_ticket',$2,$3)`,
			tenantID, ticketID, map[string]any{"ticket_id": ticketID, "ticket_number": number,
				"subject": req.Subject, "priority": req.Priority}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "support.ticket.created", EntityType: "support_ticket", EntityID: &ticketID,
			After: map[string]any{"ticket_number": number, "subject": req.Subject,
				"priority": req.Priority, "category": req.Category},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ticket, err := scanSupportTicket(a.pool.QueryRow(r.Context(),
		supportTicketSelect+` WHERE st.tenant_id=$1 AND st.id=$2`, tenantID, ticketID))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, ticket, nil)
}

func (a *API) handleGetSupportTicket(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "support.view") {
		return
	}
	a.getSupportTicket(w, r, p.ActiveTenant.ID, r.PathValue("id"))
}

func (a *API) getSupportTicket(w http.ResponseWriter, r *http.Request, tenantID, id string) {
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	ticket, err := scanSupportTicket(a.pool.QueryRow(r.Context(),
		supportTicketSelect+` WHERE st.tenant_id=$1 AND st.id=$2`, tenantID, id))
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ticket.Messages, err = a.loadSupportMessages(r, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, ticket, nil)
}

func (a *API) replySupportTicket(w http.ResponseWriter, r *http.Request, tenantID, ticketID, authorID, authorRole string) {
	var req struct {
		Body string `json:"body"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Body = strings.TrimSpace(req.Body)
	if len(req.Body) < 1 || len(req.Body) > 10000 {
		a.fail(w, r, invalid("body", "OUT_OF_RANGE", "Reply must be between 1 and 10000 characters."))
		return
	}
	var status string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status FROM support_tickets WHERE tenant_id=$1 AND id=$2`,
		tenantID, ticketID).Scan(&status); err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	} else if err != nil {
		a.fail(w, r, err)
		return
	}
	if status == "closed" {
		writeError(w, r, http.StatusConflict, "TICKET_CLOSED", "Reopen the ticket before replying.")
		return
	}
	nextStatus := status
	if authorRole == "requester" && (status == "resolved" || status == "pending") {
		nextStatus = "open"
	}
	if authorRole == "support" && status == "open" {
		nextStatus = "pending"
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO support_ticket_messages (tenant_id, ticket_id, author_user_id, author_role, body)
			VALUES ($1,$2,$3,$4,$5)`, tenantID, ticketID, authorID, authorRole, req.Body); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE support_tickets
			SET last_reply_at=now(), status=$3::varchar, updated_at=now(),
			    first_response_at=CASE WHEN $4::text='support' THEN COALESCE(first_response_at, now()) ELSE first_response_at END,
			    resolved_at=CASE WHEN $3::text IN ('resolved','closed') THEN COALESCE(resolved_at, now()) ELSE NULL END
			WHERE tenant_id=$1 AND id=$2`, tenantID, ticketID, nextStatus, authorRole); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'support.ticket.replied','support_ticket',$2,$3)`,
			tenantID, ticketID, map[string]any{"ticket_id": ticketID, "author_role": authorRole}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &authorID,
			Action: "support.ticket.replied", EntityType: "support_ticket", EntityID: &ticketID,
			After:         map[string]any{"author_role": authorRole, "status": nextStatus},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.getSupportTicket(w, r, tenantID, ticketID)
}

func (a *API) handleReplySupportTicket(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "support.reply") {
		return
	}
	a.replySupportTicket(w, r, p.ActiveTenant.ID, r.PathValue("id"), p.User.ID, "requester")
}

func (a *API) updateSupportTicket(w http.ResponseWriter, r *http.Request, tenantID, ticketID string) {
	var req struct {
		Status     *string `json:"status"`
		Priority   *string `json:"priority"`
		AssignedTo *string `json:"assigned_to"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var status, priority string
	var assignedTo *string
	err := a.pool.QueryRow(r.Context(), `
		SELECT status, priority, assigned_to::text FROM support_tickets
		WHERE tenant_id=$1 AND id=$2`, tenantID, ticketID).Scan(&status, &priority, &assignedTo)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Status != nil {
		s := strings.TrimSpace(*req.Status)
		if !validTicketStatus(s) {
			a.fail(w, r, invalid("status", "INVALID", "Unknown ticket status."))
			return
		}
		status = s
	}
	if req.Priority != nil {
		v := strings.TrimSpace(*req.Priority)
		if !validTicketPriority(v) {
			a.fail(w, r, invalid("priority", "INVALID", "Unknown ticket priority."))
			return
		}
		priority = v
	}
	if req.AssignedTo != nil {
		v := strings.TrimSpace(*req.AssignedTo)
		if v == "" {
			assignedTo = nil
		} else {
			if _, err := uuid.Parse(v); err != nil {
				a.fail(w, r, invalid("assigned_to", "INVALID_UUID", "Assignee id is invalid."))
				return
			}
			var exists bool
			if err := a.pool.QueryRow(r.Context(), `
				SELECT EXISTS(SELECT 1 FROM users WHERE id=$1)`, v).Scan(&exists); err != nil || !exists {
				a.fail(w, r, invalid("assigned_to", "NOT_FOUND", "Assignee was not found."))
				return
			}
			assignedTo = &v
		}
	}
	var assignee string
	if assignedTo != nil {
		assignee = *assignedTo
	}
	_, err = a.pool.Exec(r.Context(), `
		UPDATE support_tickets st
		SET status=$3::text, priority=$4::text, assigned_to=NULLIF($5::text,'')::uuid,
		    closed_at=CASE WHEN $3::text='closed' THEN COALESCE(closed_at, now()) ELSE NULL END,
		    resolved_at=CASE WHEN $3::text IN ('resolved','closed') THEN COALESCE(resolved_at, now()) ELSE NULL END,
		    first_response_due_at=st.created_at + make_interval(hours => sla.first_response_hours),
		    resolution_due_at=st.created_at + make_interval(hours => sla.resolution_hours),
		    updated_at=now()
		FROM support_sla_policies sla
		WHERE st.tenant_id=$1 AND st.id=$2 AND sla.priority=$4`, tenantID, ticketID, status, priority, assignee)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.getSupportTicket(w, r, tenantID, ticketID)
}

func (a *API) handleUpdateSupportTicket(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "support.manage") {
		return
	}
	a.updateSupportTicket(w, r, p.ActiveTenant.ID, r.PathValue("id"))
}

// ---- Platform support views (any tenant, gated by platform admin) ----

func (a *API) handlePlatformListSupportTickets(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	rows, err := a.pool.Query(r.Context(), supportTicketSelect+`
		WHERE ($1='' OR st.status=$1)
		ORDER BY CASE st.priority WHEN 'urgent' THEN 0 WHEN 'high' THEN 1 WHEN 'normal' THEN 2 ELSE 3 END,
		         st.updated_at DESC
		LIMIT 300`, status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []supportTicket{}
	for rows.Next() {
		t, err := scanSupportTicket(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, t)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handlePlatformGetSupportTicket(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var tenantID string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT tenant_id FROM support_tickets WHERE id=$1`, id).Scan(&tenantID); err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	} else if err != nil {
		a.fail(w, r, err)
		return
	}
	a.getSupportTicket(w, r, tenantID, id)
}

func (a *API) handlePlatformReplySupportTicket(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var tenantID string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT tenant_id FROM support_tickets WHERE id=$1`, id).Scan(&tenantID); err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	} else if err != nil {
		a.fail(w, r, err)
		return
	}
	a.replySupportTicket(w, r, tenantID, id, p.User.ID, "support")
}

func (a *API) handlePlatformUpdateSupportTicket(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var tenantID string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT tenant_id FROM support_tickets WHERE id=$1`, id).Scan(&tenantID); err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	} else if err != nil {
		a.fail(w, r, err)
		return
	}
	a.updateSupportTicket(w, r, tenantID, id)
}

type supportSLASummary struct {
	Total             int     `json:"total"`
	Open              int     `json:"open"`
	OnTrack           int     `json:"on_track"`
	AtRisk            int     `json:"at_risk"`
	Breached          int     `json:"breached"`
	Met               int     `json:"met"`
	AvgFirstResponseH float64 `json:"avg_first_response_hours"`
	FirstResponseRate float64 `json:"first_response_rate"`
	ResolutionRate    float64 `json:"resolution_rate"`
}

func (a *API) supportSLASummary(r *http.Request, tenantID string) (supportSLASummary, error) {
	var summary supportSLASummary
	rows, err := a.pool.Query(r.Context(), supportTicketSelect+`
		WHERE ($1='' OR st.tenant_id=NULLIF($1,'')::uuid)
		ORDER BY st.created_at DESC LIMIT 1000`, tenantID)
	if err != nil {
		return summary, err
	}
	defer rows.Close()
	var responseSamples int
	var responseHours float64
	for rows.Next() {
		ticket, err := scanSupportTicket(rows)
		if err != nil {
			return summary, err
		}
		summary.Total++
		resolved := ticket.Status == "resolved" || ticket.Status == "closed"
		if !resolved {
			summary.Open++
		}
		switch ticket.SLAState {
		case "on_track":
			summary.OnTrack++
		case "at_risk":
			summary.AtRisk++
		case "breached":
			summary.Breached++
		case "met":
			summary.Met++
		}
		if ticket.FirstResponseAt != nil {
			responseSamples++
			responseHours += ticket.FirstResponseAt.Sub(ticket.CreatedAt).Hours()
		}
	}
	if err := rows.Err(); err != nil {
		return summary, err
	}
	if responseSamples > 0 {
		summary.AvgFirstResponseH = responseHours / float64(responseSamples)
	}
	if summary.Total > 0 {
		summary.FirstResponseRate = float64(responseSamples) / float64(summary.Total) * 100
		summary.ResolutionRate = float64(summary.Met) / float64(summary.Total) * 100
	}
	return summary, nil
}

func (a *API) handleSupportSLA(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "support.view") {
		return
	}
	summary, err := a.supportSLASummary(r, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, summary, nil)
}

func (a *API) handlePlatformSupportSLA(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	summary, err := a.supportSLASummary(r, "")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, summary, nil)
}
