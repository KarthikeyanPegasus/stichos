package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

type attachment struct {
	ID               string    `json:"id"`
	OriginalFilename string    `json:"original_filename"`
	MimeType         string    `json:"mime_type"`
	SizeBytes        int64     `json:"size_bytes"`
	EntityType       *string   `json:"entity_type,omitempty"`
	EntityID         *string   `json:"entity_id,omitempty"`
	UploadedBy       *string   `json:"uploaded_by,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	DownloadURL      string    `json:"download_url"`
}

const maxUploadBytes = 10 << 20

var safeExtension = regexp.MustCompile(`^\.[a-zA-Z0-9]{1,10}$`)

// safeInlineImage allows only raster formats to render inline. SVG and other
// active formats are forced to download so they cannot execute in our origin.
func safeInlineImage(mimeType string) bool {
	switch strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0])) {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif":
		return true
	default:
		return false
	}
}

func (a *API) handleListAttachments(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "documents.view") {
		return
	}
	entityType := strings.TrimSpace(r.URL.Query().Get("entity_type"))
	entityID := strings.TrimSpace(r.URL.Query().Get("entity_id"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, original_filename, mime_type, size_bytes, entity_type, entity_id, uploaded_by, created_at
		FROM attachments
		WHERE tenant_id=$1
		  AND ($2='' OR entity_type=$2)
		  AND (NULLIF($3,'')::uuid IS NULL OR entity_id=NULLIF($3,'')::uuid)
		ORDER BY created_at DESC LIMIT 200`, p.ActiveTenant.ID, entityType, entityID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []attachment{}
	for rows.Next() {
		var at attachment
		if err := rows.Scan(&at.ID, &at.OriginalFilename, &at.MimeType, &at.SizeBytes,
			&at.EntityType, &at.EntityID, &at.UploadedBy, &at.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		at.DownloadURL = "/api/v1/attachments/" + at.ID + "/download"
		out = append(out, at)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleUploadAttachment(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "documents.create") {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		a.fail(w, r, invalid("file", "TOO_LARGE", "Upload a file up to 10 MB."))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		a.fail(w, r, invalid("file", "REQUIRED", "Select a file to upload."))
		return
	}
	defer file.Close()
	if header.Size > maxUploadBytes {
		a.fail(w, r, invalid("file", "TOO_LARGE", "Upload a file up to 10 MB."))
		return
	}
	if err := a.checkUsageEntitlement(r.Context(), p.ActiveTenant.ID, "storage_gb", header.Size); err != nil {
		a.fail(w, r, err)
		return
	}
	entityType := strings.TrimSpace(r.FormValue("entity_type"))
	entityID := strings.TrimSpace(r.FormValue("entity_id"))
	if len(entityType) > 80 {
		a.fail(w, r, invalid("entity_type", "TOO_LONG", "Entity type must be 80 characters or fewer."))
		return
	}
	if entityID != "" {
		if _, err := uuid.Parse(entityID); err != nil {
			a.fail(w, r, invalid("entity_id", "INVALID", "Entity id must be a UUID."))
			return
		}
	}

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if !safeExtension.MatchString(ext) {
		ext = ""
	}
	tenantID := p.ActiveTenant.ID
	objectKey := fmt.Sprintf("%s/%s%s", tenantID, uuid.NewString(), ext)
	dir := filepath.Join(a.cfg.UploadDir, tenantID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		a.fail(w, r, err)
		return
	}
	fullPath := filepath.Join(a.cfg.UploadDir, objectKey)
	dest, err := os.OpenFile(fullPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(dest, hasher), io.LimitReader(file, maxUploadBytes+1))
	closeErr := dest.Close()
	if copyErr != nil || closeErr != nil || written > maxUploadBytes {
		_ = os.Remove(fullPath)
		a.fail(w, r, invalid("file", "TOO_LARGE", "Upload a file up to 10 MB."))
		return
	}
	mimeType := mime.TypeByExtension(ext)
	if mimeType == "" {
		mimeType = header.Header.Get("Content-Type")
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	checksum := hex.EncodeToString(hasher.Sum(nil))
	if a.cfg.MalwareScanCommand != "" {
		if err := runMalwareScan(r.Context(), a.cfg.MalwareScanCommand, fullPath); err != nil {
			_ = os.Remove(fullPath)
			writeError(w, r, http.StatusUnprocessableEntity, "MALWARE_SCAN_FAILED", "The uploaded file did not pass the malware scan.")
			return
		}
	}

	var id string
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO attachments
			(tenant_id, object_key, original_filename, mime_type, size_bytes, checksum,
			 entity_type, entity_id, uploaded_by, scan_status)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),NULLIF($8,'')::uuid,$9,'clean')
		RETURNING id`,
		tenantID, objectKey, header.Filename, mimeType, written, checksum,
		entityType, entityID, p.User.ID).Scan(&id)
	if err != nil {
		_ = os.Remove(fullPath)
		a.fail(w, r, err)
		return
	}
	_ = audit.RecordPool(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "attachment.uploaded", EntityType: "attachment", EntityID: &id,
		After:         map[string]any{"filename": header.Filename, "size": written},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusCreated, map[string]any{
		"id": id, "original_filename": header.Filename, "mime_type": mimeType,
		"size_bytes": written, "download_url": "/api/v1/attachments/" + id + "/download",
	}, nil)
}

func (a *API) handleDownloadAttachment(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "documents.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var objectKey, filename, mimeType string
	var size int64
	err := a.pool.QueryRow(r.Context(), `
		SELECT object_key, original_filename, mime_type, size_bytes FROM attachments
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id).Scan(&objectKey, &filename, &mimeType, &size)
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
	disposition := "attachment"
	if safeInlineImage(mimeType) {
		disposition = "inline"
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename=%q`, disposition, filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, filename, time.Time{}, file)
}

func (a *API) handleDeleteAttachment(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "documents.delete") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var objectKey string
	var uploadedBy *string
	err := a.pool.QueryRow(r.Context(), `
		SELECT object_key, uploaded_by FROM attachments WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id).Scan(&objectKey, &uploadedBy)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if uploadedBy != nil && *uploadedBy != p.User.ID && !p.Can("settings.manage") {
		a.fail(w, r, identity.ErrForbidden)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `DELETE FROM attachments WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = os.Remove(filepath.Join(a.cfg.UploadDir, objectKey))
	_ = audit.RecordPool(r.Context(), a.pool, audit.Entry{
		TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
		Action: "attachment.deleted", EntityType: "attachment", EntityID: &id,
		CorrelationID: correlationID(r.Context()),
	})
	w.WriteHeader(http.StatusNoContent)
}

func runMalwareScan(ctx context.Context, command, path string) error {
	scanCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(scanCtx, command, path)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("malware scan failed: %w: %s", err, string(output))
	}
	return nil
}
