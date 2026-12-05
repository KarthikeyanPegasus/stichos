package httpapi

import (
	"encoding/json"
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

func (a *API) handleListInspectionPhotos(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.view") {
		return
	}
	inspectionID := r.PathValue("id")
	if _, err := uuid.Parse(inspectionID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT ph.id, ph.attachment_id, at.original_filename, at.mime_type, ph.caption,
		       ph.annotation::text, COALESCE(ph.defect_id::text,''), ph.created_at
		FROM qc_inspection_photos ph
		JOIN attachments at ON at.tenant_id=ph.tenant_id AND at.id=ph.attachment_id
		WHERE ph.tenant_id=$1 AND ph.inspection_id=$2 ORDER BY ph.created_at DESC`,
		p.ActiveTenant.ID, inspectionID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, attachmentID, filename, mimeType, caption, annotation, defectID string
		var createdAt time.Time
		if err := rows.Scan(&id, &attachmentID, &filename, &mimeType, &caption, &annotation,
			&defectID, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "attachment_id": attachmentID,
			"filename": filename, "mime_type": mimeType, "caption": caption,
			"annotation": json.RawMessage(annotation), "defect_id": defectID,
			"download_url": "/api/v1/attachments/" + attachmentID + "/download",
			"created_at":   createdAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateInspectionPhoto(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.edit") {
		return
	}
	inspectionID := r.PathValue("id")
	if _, err := uuid.Parse(inspectionID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		AttachmentID string          `json:"attachment_id"`
		DefectID     string          `json:"defect_id"`
		Caption      string          `json:"caption"`
		Annotation   json.RawMessage `json:"annotation"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.AttachmentID); err != nil {
		a.fail(w, r, invalid("attachment_id", "INVALID", "Upload a file first and provide its attachment id."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM qc_inspections WHERE tenant_id=$1 AND id=$2)`,
		tenantID, inspectionID).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}
	if err := a.pool.QueryRow(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM attachments WHERE tenant_id=$1 AND id=$2)`,
		tenantID, req.AttachmentID).Scan(&exists); err != nil || !exists {
		a.fail(w, r, invalid("attachment_id", "NOT_FOUND", "Attachment was not found."))
		return
	}
	if req.DefectID != "" {
		if _, err := uuid.Parse(req.DefectID); err != nil {
			a.fail(w, r, invalid("defect_id", "INVALID", "Select a valid defect."))
			return
		}
	}
	annotation := req.Annotation
	if len(annotation) == 0 {
		annotation = json.RawMessage(`{}`)
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO qc_inspection_photos (tenant_id, inspection_id, defect_id, attachment_id,
		  caption, annotation, created_by)
		VALUES ($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7) RETURNING id`,
		tenantID, inspectionID, req.DefectID, req.AttachmentID, strings.TrimSpace(req.Caption),
		annotation, p.User.ID).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "quality.inspection_photo_added", EntityType: "qc_inspection", EntityID: &inspectionID,
		After:         map[string]any{"photo_id": id, "attachment_id": req.AttachmentID},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleDeleteInspectionPhoto(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM qc_inspection_photos WHERE tenant_id=$1 AND id=$2`,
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

func (a *API) handleListCAPA(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.view") {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT c.id, c.capa_number, c.title, c.source_type, COALESCE(c.inspection_id::text,''),
		       COALESCE(c.defect_id::text,''), COALESCE(c.complaint_id::text,''),
		       c.problem, COALESCE(c.root_cause,''), COALESCE(c.corrective_action,''),
		       COALESCE(c.preventive_action,''), COALESCE(u.display_name,''), c.due_date::text,
		       c.status, COALESCE(c.effectiveness_notes,''), c.closed_at, c.created_at
		FROM capa_actions c
		LEFT JOIN users u ON u.id=c.owner_user_id
		WHERE c.tenant_id=$1 AND (NULLIF($2,'')='' OR c.status=$2)
		ORDER BY c.created_at DESC LIMIT 200`, p.ActiveTenant.ID, status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, number, title, source, inspectionID, defectID, complaintID, problem, rootCause, corrective, preventive, owner, due, state, effectiveness string
		var closedAt *time.Time
		var createdAt time.Time
		if err := rows.Scan(&id, &number, &title, &source, &inspectionID, &defectID, &complaintID,
			&problem, &rootCause, &corrective, &preventive, &owner, &due, &state,
			&effectiveness, &closedAt, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "capa_number": number, "title": title,
			"source_type": source, "inspection_id": inspectionID, "defect_id": defectID,
			"complaint_id": complaintID, "problem": problem, "root_cause": rootCause,
			"corrective_action": corrective, "preventive_action": preventive,
			"owner_name": owner, "due_date": due, "status": state,
			"effectiveness_notes": effectiveness, "closed_at": closedAt, "created_at": createdAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateCAPA(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.edit") {
		return
	}
	var req struct {
		Title            string `json:"title"`
		SourceType       string `json:"source_type"`
		InspectionID     string `json:"inspection_id"`
		DefectID         string `json:"defect_id"`
		ComplaintID      string `json:"complaint_id"`
		Problem          string `json:"problem"`
		RootCause        string `json:"root_cause"`
		CorrectiveAction string `json:"corrective_action"`
		PreventiveAction string `json:"preventive_action"`
		OwnerUserID      string `json:"owner_user_id"`
		DueDate          string `json:"due_date"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	req.Problem = strings.TrimSpace(req.Problem)
	if req.Title == "" || len(req.Title) > 200 || len(req.Problem) < 5 {
		a.fail(w, r, invalid("title", "REQUIRED", "CAPA title and problem description are required."))
		return
	}
	switch req.SourceType {
	case "inspection", "defect", "complaint", "other":
	default:
		a.fail(w, r, invalid("source_type", "INVALID", "Source type is not supported."))
		return
	}
	var due any
	if strings.TrimSpace(req.DueDate) != "" {
		parsed, err := parseDate(req.DueDate, "due_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		due = parsed.Format("2006-01-02")
	}
	tenantID := p.ActiveTenant.ID
	var id, number string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		generated, err := numbering.Next(r.Context(), tx, tenantID, "capa", "CAPA-", 5)
		if err != nil {
			return err
		}
		number = generated
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO capa_actions (tenant_id, capa_number, title, source_type, inspection_id,
			  defect_id, complaint_id, problem, root_cause, corrective_action, preventive_action,
			  owner_user_id, due_date, created_by)
			VALUES ($1,$2,$3,$4,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,NULLIF($7,'')::uuid,
			  $8,NULLIF($9,''),NULLIF($10,''),NULLIF($11,''),NULLIF($12,'')::uuid,$13,$14) RETURNING id`,
			tenantID, number, req.Title, req.SourceType, req.InspectionID, req.DefectID,
			req.ComplaintID, req.Problem, req.RootCause, req.CorrectiveAction, req.PreventiveAction,
			req.OwnerUserID, due, p.User.ID).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "quality.capa_created", EntityType: "capa_action", EntityID: &id,
			After:         map[string]any{"number": number, "source_type": req.SourceType},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id, "capa_number": number}, nil)
}

func (a *API) handleUpdateCAPA(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Status             *string `json:"status"`
		RootCause          *string `json:"root_cause"`
		CorrectiveAction   *string `json:"corrective_action"`
		PreventiveAction   *string `json:"preventive_action"`
		EffectivenessNotes *string `json:"effectiveness_notes"`
		OwnerUserID        *string `json:"owner_user_id"`
		DueDate            *string `json:"due_date"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Status != nil {
		switch *req.Status {
		case "open", "in_progress", "verification", "closed", "cancelled":
		default:
			a.fail(w, r, invalid("status", "INVALID", "Status is not supported."))
			return
		}
	}
	var due any
	if req.DueDate != nil && strings.TrimSpace(*req.DueDate) != "" {
		parsed, err := parseDate(*req.DueDate, "due_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		due = parsed.Format("2006-01-02")
	}
	tenantID := p.ActiveTenant.ID
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE capa_actions SET status=COALESCE($3,status), root_cause=COALESCE($4,root_cause),
		    corrective_action=COALESCE($5,corrective_action), preventive_action=COALESCE($6,preventive_action),
		    effectiveness_notes=COALESCE($7,effectiveness_notes),
		    owner_user_id=COALESCE(NULLIF($8,'')::uuid,owner_user_id),
		    due_date=COALESCE($9::date,due_date),
		    closed_at=CASE WHEN $3='closed' THEN now() ELSE closed_at END,
		    updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, tenantID, id, req.Status, req.RootCause,
		req.CorrectiveAction, req.PreventiveAction, req.EffectivenessNotes, req.OwnerUserID, due)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "quality.capa_updated", EntityType: "capa_action", EntityID: &id,
		After: map[string]any{"status": req.Status}, CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}
