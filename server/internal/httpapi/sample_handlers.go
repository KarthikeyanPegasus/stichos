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

type sample struct {
	ID              string     `json:"id"`
	SampleNumber    string     `json:"sample_number"`
	CustomerID      *string    `json:"customer_id,omitempty"`
	CustomerName    *string    `json:"customer_name,omitempty"`
	StyleName       string     `json:"style_name"`
	Description     *string    `json:"description,omitempty"`
	Status          string     `json:"status"`
	CurrentRevision int        `json:"current_revision"`
	RequestedDate   string     `json:"requested_date"`
	DueDate         *string    `json:"due_date,omitempty"`
	ApprovedAt      *time.Time `json:"approved_at,omitempty"`
	RejectionReason *string    `json:"rejection_reason,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	Version         int        `json:"version"`
}

type sampleRevision struct {
	ID             string     `json:"id"`
	RevisionNumber int        `json:"revision_number"`
	Notes          *string    `json:"notes,omitempty"`
	Status         string     `json:"status"`
	SubmittedAt    *time.Time `json:"submitted_at,omitempty"`
	ReviewerNotes  *string    `json:"reviewer_notes,omitempty"`
	DecidedAt      *time.Time `json:"decided_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

const sampleSelect = `
	SELECT s.id, s.sample_number, s.customer_id, c.name, s.style_name, s.description, s.status,
	       s.current_revision, s.requested_date::text, s.due_date::text, s.approved_at,
	       s.rejection_reason, s.created_at, s.updated_at, s.version
	FROM samples s
	LEFT JOIN customers c ON c.tenant_id = s.tenant_id AND c.id = s.customer_id`

func scanSample(row rowScanner) (sample, error) {
	var s sample
	err := row.Scan(&s.ID, &s.SampleNumber, &s.CustomerID, &s.CustomerName, &s.StyleName,
		&s.Description, &s.Status, &s.CurrentRevision, &s.RequestedDate, &s.DueDate,
		&s.ApprovedAt, &s.RejectionReason, &s.CreatedAt, &s.UpdatedAt, &s.Version)
	return s, err
}

func (a *API) handleListSamples(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.view") {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	rows, err := a.pool.Query(r.Context(), sampleSelect+`
		WHERE s.tenant_id=$1
		  AND ($2='' OR s.status=$2)
		  AND ($3='' OR s.style_name ILIKE '%'||$3||'%' OR s.sample_number ILIKE '%'||$3||'%' OR c.name ILIKE '%'||$3||'%')
		ORDER BY s.created_at DESC LIMIT 200`, p.ActiveTenant.ID, status, search)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []sample{}
	for rows.Next() {
		item, err := scanSample(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateSample(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.edit") {
		return
	}
	var req struct {
		CustomerID    string `json:"customer_id"`
		StyleName     string `json:"style_name"`
		Description   string `json:"description"`
		RequestedDate string `json:"requested_date"`
		DueDate       string `json:"due_date"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	style := strings.TrimSpace(req.StyleName)
	if style == "" || len(style) > 200 {
		a.fail(w, r, invalid("style_name", "INVALID", "Style name is required (up to 200 characters)."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var customerID *string
	if strings.TrimSpace(req.CustomerID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(req.CustomerID))
		if err != nil {
			a.fail(w, r, invalid("customer_id", "INVALID", "Select a valid customer."))
			return
		}
		value := parsed.String()
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM customers WHERE tenant_id=$1 AND id=$2)`,
			tenantID, value).Scan(&exists); err != nil {
			a.fail(w, r, err)
			return
		}
		if !exists {
			a.fail(w, r, invalid("customer_id", "NOT_FOUND", "Customer was not found."))
			return
		}
		customerID = &value
	}
	requested := time.Now().Format("2006-01-02")
	if strings.TrimSpace(req.RequestedDate) != "" {
		if _, err := time.Parse("2006-01-02", strings.TrimSpace(req.RequestedDate)); err != nil {
			a.fail(w, r, invalid("requested_date", "INVALID", "Requested date must be YYYY-MM-DD."))
			return
		}
		requested = strings.TrimSpace(req.RequestedDate)
	}
	var due any
	if strings.TrimSpace(req.DueDate) != "" {
		dueDate, err := time.Parse("2006-01-02", strings.TrimSpace(req.DueDate))
		if err != nil {
			a.fail(w, r, invalid("due_date", "INVALID", "Due date must be YYYY-MM-DD."))
			return
		}
		requestedDate, _ := time.Parse("2006-01-02", requested)
		if dueDate.Before(requestedDate) {
			a.fail(w, r, invalid("due_date", "INVALID", "Due date cannot be before the requested date."))
			return
		}
		due = dueDate.Format("2006-01-02")
	}
	var created sample
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "sample", "SMP-", 5)
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO samples (tenant_id, sample_number, customer_id, style_name, description,
			  status, current_revision, requested_date, due_date, created_by, updated_by)
			VALUES ($1,$2,$3,$4,NULLIF($5,''),'requested',1,$6,$7,$8,$8) RETURNING id`,
			tenantID, number, customerID, style, strings.TrimSpace(req.Description), requested, due,
			p.User.ID).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO sample_revisions (tenant_id, sample_id, revision_number, notes, status, created_by)
			VALUES ($1,$2,1,NULLIF($3,''),'draft',$4)`,
			tenantID, id, strings.TrimSpace(req.Description), p.User.ID); err != nil {
			return err
		}
		if err := audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "sample.created", EntityType: "sample", EntityID: &id,
			After:         map[string]any{"number": number, "style": style, "customer_id": customerID},
			CorrelationID: correlationID(r.Context()),
		}); err != nil {
			return err
		}
		row := tx.QueryRow(r.Context(), sampleSelect+` WHERE s.tenant_id=$1 AND s.id=$2`, tenantID, id)
		created, err = scanSample(row)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, created, nil)
}

func (a *API) handleGetSample(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	item, err := scanSample(a.pool.QueryRow(r.Context(), sampleSelect+` WHERE s.tenant_id=$1 AND s.id=$2`, tenantID, id))
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, revision_number, notes, status, submitted_at, reviewer_notes, decided_at, created_at
		FROM sample_revisions WHERE tenant_id=$1 AND sample_id=$2 ORDER BY revision_number DESC`, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	revisions := []sampleRevision{}
	for rows.Next() {
		var rev sampleRevision
		if err := rows.Scan(&rev.ID, &rev.RevisionNumber, &rev.Notes, &rev.Status, &rev.SubmittedAt,
			&rev.ReviewerNotes, &rev.DecidedAt, &rev.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		revisions = append(revisions, rev)
	}
	writeData(w, http.StatusOK, map[string]any{"sample": item, "revisions": revisions}, nil)
}

func (a *API) handleCreateSampleRevision(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.edit") {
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
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var status string
	var revision int
	if err := a.pool.QueryRow(r.Context(), `SELECT status, current_revision FROM samples WHERE tenant_id=$1 AND id=$2`,
		tenantID, id).Scan(&status, &revision); err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	} else if err != nil {
		a.fail(w, r, err)
		return
	}
	if status == "approved" || status == "cancelled" {
		a.fail(w, r, invalid("status", "INVALID_STATE", "Approved or cancelled samples cannot be revised."))
		return
	}
	next := revision + 1
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO sample_revisions (tenant_id, sample_id, revision_number, notes, status, created_by)
			VALUES ($1,$2,$3,NULLIF($4,''),'draft',$5)`,
			tenantID, id, next, strings.TrimSpace(req.Notes), p.User.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE samples SET current_revision=$3, status='in_development', approved_by=NULL,
			  approved_at=NULL, updated_by=$4, updated_at=now(), version=version+1
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, next, p.User.ID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "sample.revision_created", EntityType: "sample", EntityID: &id,
			After:         map[string]any{"revision": next, "notes": req.Notes},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"revision_number": next}, nil)
}

func (a *API) handleSubmitSampleRevision(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var status string
	var revision int
	if err := a.pool.QueryRow(r.Context(), `SELECT status, current_revision FROM samples WHERE tenant_id=$1 AND id=$2`,
		tenantID, id).Scan(&status, &revision); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if status == "approved" || status == "cancelled" || status == "submitted" {
		a.fail(w, r, invalid("status", "INVALID_STATE", "This sample cannot be submitted in its current state."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `
			UPDATE sample_revisions SET status='submitted', submitted_at=now()
			WHERE tenant_id=$1 AND sample_id=$2 AND revision_number=$3 AND status='draft'`,
			tenantID, id, revision)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return invalid("revision", "INVALID_STATE", "Only a draft revision can be submitted.")
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE samples SET status='submitted', updated_by=$3, updated_at=now(), version=version+1
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, p.User.ID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "sample.submitted", EntityType: "sample", EntityID: &id,
			After:         map[string]any{"revision": revision},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"status": "submitted", "revision_number": revision}, nil)
}

func (a *API) handleSampleDecision(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Decision string `json:"decision"`
		Notes    string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Decision != "approve" && req.Decision != "reject" {
		a.fail(w, r, invalid("decision", "INVALID", "Decision must be approve or reject."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var status string
	var revision int
	if err := a.pool.QueryRow(r.Context(), `SELECT status, current_revision FROM samples WHERE tenant_id=$1 AND id=$2`,
		tenantID, id).Scan(&status, &revision); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if status != "submitted" {
		a.fail(w, r, invalid("status", "INVALID_STATE", "Only submitted samples can be approved or rejected."))
		return
	}
	revisionStatus := "approved"
	if req.Decision == "reject" {
		revisionStatus = "rejected"
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE sample_revisions SET status=$4, reviewer_notes=NULLIF($5,''), decided_by=$6, decided_at=now()
			WHERE tenant_id=$1 AND sample_id=$2 AND revision_number=$3`,
			tenantID, id, revision, revisionStatus, strings.TrimSpace(req.Notes), p.User.ID); err != nil {
			return err
		}
		if req.Decision == "approve" {
			if _, err := tx.Exec(r.Context(), `
				UPDATE samples SET status='approved', approved_by=$3, approved_at=now(), rejection_reason=NULL,
				  updated_by=$3, updated_at=now(), version=version+1
				WHERE tenant_id=$1 AND id=$2`, tenantID, id, p.User.ID); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(r.Context(), `
				UPDATE samples SET status='rejected', rejection_reason=NULLIF($3,''),
				  updated_by=$4, updated_at=now(), version=version+1
				WHERE tenant_id=$1 AND id=$2`, tenantID, id, strings.TrimSpace(req.Notes), p.User.ID); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "sample." + req.Decision + "d", EntityType: "sample", EntityID: &id,
			After:         map[string]any{"revision": revision, "decision": req.Decision, "notes": req.Notes},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	result := "approved"
	if req.Decision == "reject" {
		result = "rejected"
	}
	writeData(w, http.StatusOK, map[string]any{"status": result, "revision_number": revision}, nil)
}
