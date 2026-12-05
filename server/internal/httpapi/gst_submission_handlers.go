package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleGSTProviderCallback(w http.ResponseWriter, r *http.Request) {
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	var payload struct {
		Reference     string `json:"reference"`
		Status        string `json:"status"`
		IRN           string `json:"irn"`
		EWBNumber     string `json:"ewb_number"`
		AckNo         string `json:"ack_no"`
		AckDate       string `json:"ack_date"`
		SignedQR      string `json:"signed_qr"`
		EWBValidUntil string `json:"ewb_valid_until"`
		Error         string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.Reference == "" {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	payload.Status = strings.ToLower(strings.TrimSpace(payload.Status))
	if payload.Status != "generated" && payload.Status != "failed" && payload.Status != "cancelled" {
		http.Error(w, "invalid status", http.StatusBadRequest)
		return
	}
	var tenantID, submissionID, docType string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT tenant_id, id, document_type FROM gst_document_submissions
		WHERE provider=$1 AND reference=$2`, provider, payload.Reference).
		Scan(&tenantID, &submissionID, &docType); err == pgx.ErrNoRows {
		http.Error(w, "unknown submission", http.StatusNotFound)
		return
	} else if err != nil {
		http.Error(w, "lookup failed", http.StatusInternalServerError)
		return
	}
	secret := strings.TrimSpace(a.tenantPreferenceString(r, tenantID, "gst.callback_secret"))
	if secret == "" {
		http.Error(w, "callback secret not configured", http.StatusForbidden)
		return
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(strings.ToLower(strings.TrimSpace(r.Header.Get("X-GST-Signature"))))) {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	var ackDate, ewbValidUntil *time.Time
	if payload.AckDate != "" {
		if parsed, err := time.Parse(time.RFC3339, payload.AckDate); err == nil {
			ackDate = &parsed
		}
	}
	if payload.EWBValidUntil != "" {
		if parsed, err := time.Parse(time.RFC3339, payload.EWBValidUntil); err == nil {
			ewbValidUntil = &parsed
		}
	}
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE gst_document_submissions
			SET status=$3, irn=NULLIF($4,''), ewb_number=NULLIF($5,''), ack_no=NULLIF($6,''),
			    ack_date=$7, signed_qr=NULLIF($8,''), ewb_valid_until=$9,
			    error_message=NULLIF($10,''), response=$11, attempts=attempts+1,
			    next_attempt_at=NULL, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`,
			tenantID, submissionID, payload.Status, payload.IRN, payload.EWBNumber, payload.AckNo,
			ackDate, payload.SignedQR, ewbValidUntil, payload.Error, body); err != nil {
			return err
		}
		action := "gst.document.generated"
		if payload.Status != "generated" {
			action = "gst.document." + payload.Status
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,$2,'gst_document_submission',$3,$4)`,
			tenantID, action, submissionID, map[string]any{"submission_id": submissionID,
				"document_type": docType, "status": payload.Status, "irn": payload.IRN, "ewb_number": payload.EWBNumber}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, Action: action, EntityType: "gst_document_submission",
			EntityID: &submissionID, After: map[string]any{"status": payload.Status,
				"irn": payload.IRN, "ewb_number": payload.EWBNumber, "error": payload.Error},
		})
	})
	if err != nil {
		http.Error(w, "update failed", http.StatusInternalServerError)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "processed"}, nil)
}

func (a *API) loadGSTSubmission(w http.ResponseWriter, r *http.Request, tenantID, id string) {
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, invoice_id, document_type, status, provider, COALESCE(reference,''),
		       COALESCE(irn,''), COALESCE(ewb_number,''), COALESCE(ack_no,''),
		       COALESCE(signed_qr,''), ewb_valid_until, COALESCE(transport_mode,''),
		       COALESCE(vehicle_number,''), COALESCE(distance_km,0), attempts,
		       COALESCE(error_message,''), response, created_at, updated_at
		FROM gst_document_submissions WHERE tenant_id=$1 AND id=$2`, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	if !rows.Next() {
		a.fail(w, r, errNotFound)
		return
	}
	var sid, invoiceID, docType, status, provider, reference, irn, ewb, ackNo, signedQR string
	var transportMode, vehicleNumber, errMsg string
	var distanceKM, attempts int
	var ewbValidUntil *time.Time
	var response []byte
	var createdAt, updatedAt time.Time
	if err := rows.Scan(&sid, &invoiceID, &docType, &status, &provider, &reference, &irn, &ewb,
		&ackNo, &signedQR, &ewbValidUntil, &transportMode, &vehicleNumber, &distanceKM,
		&attempts, &errMsg, &response, &createdAt, &updatedAt); err != nil {
		a.fail(w, r, err)
		return
	}
	var responseJSON any
	_ = json.Unmarshal(response, &responseJSON)
	writeData(w, http.StatusOK, map[string]any{
		"id": sid, "invoice_id": invoiceID, "document_type": docType, "status": status,
		"provider": provider, "reference": reference, "irn": irn, "ewb_number": ewb,
		"ack_no": ackNo, "signed_qr": signedQR, "ewb_valid_until": ewbValidUntil,
		"transport_mode": transportMode, "vehicle_number": vehicleNumber,
		"distance_km": distanceKM, "attempts": attempts, "error_message": errMsg,
		"response": responseJSON, "created_at": createdAt, "updated_at": updatedAt,
	}, nil)
}

func (a *API) handleGetGSTSubmission(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	a.loadGSTSubmission(w, r, p.ActiveTenant.ID, id)
}

func (a *API) handleRetryGSTSubmission(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.post") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var status string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status FROM gst_document_submissions WHERE tenant_id=$1 AND id=$2`,
		tenantID, id).Scan(&status); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if status == "generated" {
		writeError(w, r, http.StatusConflict, "ALREADY_GENERATED", "This document has already been generated.")
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE gst_document_submissions
			SET status='queued', error_message=NULL, last_error=NULL, next_attempt_at=now(), updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'gst.document.requested','gst_document_submission',$2,$3)`,
			tenantID, id, map[string]any{"submission_id": id, "retry": true}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "gst.document.retried", EntityType: "gst_document_submission", EntityID: &id,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.loadGSTSubmission(w, r, tenantID, id)
}

func (a *API) handleCancelGSTSubmission(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.post") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var status string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status FROM gst_document_submissions WHERE tenant_id=$1 AND id=$2`,
		tenantID, id).Scan(&status); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if status == "generated" {
		writeError(w, r, http.StatusConflict, "ALREADY_GENERATED", "Cancel through the GSP portal before reissuing.")
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE gst_document_submissions SET status='cancelled', next_attempt_at=NULL, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "gst.document.cancelled", EntityType: "gst_document_submission", EntityID: &id,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.loadGSTSubmission(w, r, tenantID, id)
}
