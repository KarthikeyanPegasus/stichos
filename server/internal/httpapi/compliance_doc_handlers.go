package httpapi

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

type dispatchComplianceDoc struct {
	ID             string    `json:"id"`
	DeliveryID     string    `json:"delivery_id"`
	DocType        string    `json:"doc_type"`
	DocumentNumber string    `json:"document_number"`
	Title          string    `json:"title"`
	Issuer         string    `json:"issuer"`
	IssuedDate     *string   `json:"issued_date,omitempty"`
	ExpiryDate     *string   `json:"expiry_date,omitempty"`
	Result         string    `json:"result"`
	Status         string    `json:"status"`
	AttachmentID   *string   `json:"attachment_id,omitempty"`
	AttachmentName *string   `json:"attachment_name,omitempty"`
	DownloadURL    *string   `json:"download_url,omitempty"`
	Notes          string    `json:"notes"`
	VisibleToBuyer bool      `json:"visible_to_buyer"`
	CreatedAt      time.Time `json:"created_at"`
}

func (a *API) handleListDeliveryComplianceDocs(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.view") {
		return
	}
	deliveryID := r.PathValue("id")
	if _, err := uuid.Parse(deliveryID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	docs, err := a.loadDeliveryComplianceDocs(r, p.ActiveTenant.ID, deliveryID, false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, docs, nil)
}

func (a *API) loadDeliveryComplianceDocs(r *http.Request, tenantID, deliveryID string, buyerOnly bool) ([]dispatchComplianceDoc, error) {
	rows, err := a.pool.Query(r.Context(), `
		SELECT d.id, d.delivery_id, d.doc_type, d.document_number, d.title, d.issuer,
		       d.issued_date::text, d.expiry_date::text, d.result, d.attachment_id,
		       at.original_filename, COALESCE(d.notes,''), d.visible_to_buyer, d.created_at
		FROM dispatch_compliance_docs d
		LEFT JOIN attachments at ON at.tenant_id=d.tenant_id AND at.id=d.attachment_id
		WHERE d.tenant_id=$1 AND d.delivery_id=$2 AND (NOT $3 OR d.visible_to_buyer)
		ORDER BY d.created_at DESC`, tenantID, deliveryID, buyerOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	today := time.Now().Format("2006-01-02")
	out := []dispatchComplianceDoc{}
	for rows.Next() {
		var doc dispatchComplianceDoc
		if err := rows.Scan(&doc.ID, &doc.DeliveryID, &doc.DocType, &doc.DocumentNumber,
			&doc.Title, &doc.Issuer, &doc.IssuedDate, &doc.ExpiryDate, &doc.Result,
			&doc.AttachmentID, &doc.AttachmentName, &doc.Notes, &doc.VisibleToBuyer,
			&doc.CreatedAt); err != nil {
			return nil, err
		}
		switch {
		case doc.Result == "fail":
			doc.Status = "failed"
		case doc.ExpiryDate != nil && *doc.ExpiryDate != "" && *doc.ExpiryDate < today:
			doc.Status = "expired"
		case doc.Result == "not_applicable":
			doc.Status = "not applicable"
		default:
			doc.Status = "valid"
		}
		if doc.AttachmentID != nil {
			url := "/api/v1/attachments/" + *doc.AttachmentID + "/download"
			doc.DownloadURL = &url
		}
		out = append(out, doc)
	}
	return out, rows.Err()
}

func (a *API) handleCreateDeliveryComplianceDoc(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
		return
	}
	deliveryID := r.PathValue("id")
	if _, err := uuid.Parse(deliveryID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		DocType        string `json:"doc_type"`
		DocumentNumber string `json:"document_number"`
		Title          string `json:"title"`
		Issuer         string `json:"issuer"`
		IssuedDate     string `json:"issued_date"`
		ExpiryDate     string `json:"expiry_date"`
		Result         string `json:"result"`
		AttachmentID   string `json:"attachment_id"`
		Notes          string `json:"notes"`
		VisibleToBuyer bool   `json:"visible_to_buyer"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" || len(req.Title) > 200 {
		a.fail(w, r, invalid("title", "REQUIRED", "Document title is required."))
		return
	}
	switch req.DocType {
	case "test_certificate", "certificate_of_analysis", "compliance_certificate", "inspection_report", "other":
	default:
		a.fail(w, r, invalid("doc_type", "INVALID", "Document type is not supported."))
		return
	}
	if req.Result != "pass" && req.Result != "fail" && req.Result != "not_applicable" {
		a.fail(w, r, invalid("result", "INVALID", "Result must be pass, fail or not_applicable."))
		return
	}
	var issued, expiry any
	if strings.TrimSpace(req.IssuedDate) != "" {
		parsed, err := parseDate(req.IssuedDate, "issued_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		issued = parsed.Format("2006-01-02")
	}
	if strings.TrimSpace(req.ExpiryDate) != "" {
		parsed, err := parseDate(req.ExpiryDate, "expiry_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		expiry = parsed.Format("2006-01-02")
	}
	tenantID := p.ActiveTenant.ID
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM deliveries WHERE tenant_id=$1 AND id=$2)`,
		tenantID, deliveryID).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}
	if req.AttachmentID != "" {
		if _, err := uuid.Parse(req.AttachmentID); err != nil {
			a.fail(w, r, invalid("attachment_id", "INVALID", "Select a valid attachment."))
			return
		}
		if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM attachments WHERE tenant_id=$1 AND id=$2)`,
			tenantID, req.AttachmentID).Scan(&exists); err != nil || !exists {
			a.fail(w, r, invalid("attachment_id", "NOT_FOUND", "Attachment was not found."))
			return
		}
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO dispatch_compliance_docs (tenant_id, delivery_id, doc_type, document_number,
		  title, issuer, issued_date, expiry_date, result, attachment_id, notes, visible_to_buyer, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')::uuid,$11,$12,$13) RETURNING id`,
		tenantID, deliveryID, req.DocType, strings.TrimSpace(req.DocumentNumber),
		req.Title, strings.TrimSpace(req.Issuer), issued, expiry, req.Result,
		req.AttachmentID, nullIfEmpty(req.Notes), req.VisibleToBuyer, p.User.ID).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "delivery.compliance_doc_added", EntityType: "delivery", EntityID: &deliveryID,
		After: map[string]any{"doc_id": id, "type": req.DocType, "title": req.Title,
			"result": req.Result},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleDeleteDeliveryComplianceDoc(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
		return
	}
	deliveryID := r.PathValue("id")
	docID := r.PathValue("docID")
	if _, err := uuid.Parse(deliveryID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if _, err := uuid.Parse(docID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM dispatch_compliance_docs WHERE tenant_id=$1 AND delivery_id=$2 AND id=$3`,
		p.ActiveTenant.ID, deliveryID, docID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
		Action: "delivery.compliance_doc_deleted", EntityType: "delivery", EntityID: &deliveryID,
		After: map[string]any{"doc_id": docID}, CorrelationID: correlationID(r.Context()),
	})
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) handlePortalComplianceDocDownload(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	orderID := strings.TrimSpace(r.PathValue("orderID"))
	deliveryID := strings.TrimSpace(r.PathValue("deliveryID"))
	docID := strings.TrimSpace(r.PathValue("docID"))
	tenantID, _, _, _, _, ok := a.portalOrderContext(r, ids, orderID)
	if !ok {
		a.fail(w, r, errNotFound)
		return
	}
	var objectKey, filename, mimeType string
	err := a.pool.QueryRow(r.Context(), `
		SELECT at.object_key, at.original_filename, at.mime_type
		FROM dispatch_compliance_docs d
		JOIN attachments at ON at.tenant_id=d.tenant_id AND at.id=d.attachment_id
		WHERE d.tenant_id=$1 AND d.delivery_id=$2 AND d.id=$3 AND d.visible_to_buyer
		  AND EXISTS (SELECT 1 FROM deliveries dv WHERE dv.tenant_id=$1 AND dv.id=$2 AND dv.order_id=$4)`,
		tenantID, deliveryID, docID, orderID).Scan(&objectKey, &filename, &mimeType)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	fullPath := filepath.Join(a.cfg.UploadDir, objectKey)
	file, err := os.Open(fullPath)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, filename, time.Time{}, file)
}
