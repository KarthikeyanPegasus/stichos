package httpapi

import (
	"context"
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

const currentDPAVersion = "2026-12-01"

// ---------------------------------------------------------------------------
// Trust centre: compliance status, subprocessors and DPA acceptance
// ---------------------------------------------------------------------------

func (a *API) handleComplianceStatus(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "privacy.view") {
		return
	}
	tenantID := p.ActiveTenant.ID
	var dpaVersion, signatory, acceptedAt *string
	_ = a.pool.QueryRow(r.Context(), `
		SELECT version, signatory_name, accepted_at::text
		FROM tenant_dpa_acceptances WHERE tenant_id=$1
		ORDER BY accepted_at DESC LIMIT 1`, tenantID).Scan(&dpaVersion, &signatory, &acceptedAt)
	var pending, completed int
	_ = a.pool.QueryRow(r.Context(), `
		SELECT count(*) FILTER (WHERE status='pending'),
		       count(*) FILTER (WHERE status='completed')
		FROM data_subject_requests WHERE tenant_id=$1`, tenantID).Scan(&pending, &completed)
	var subprocessors int
	_ = a.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM subprocessors WHERE status='active'`).Scan(&subprocessors)

	writeData(w, http.StatusOK, map[string]any{
		"soc2": map[string]any{
			"status":        "not_certified",
			"note":          "Technical controls are implemented and mapped to the Trust Services Criteria, but no independent SOC 2 Type I/II report exists yet.",
			"documentation": "docs/SECURITY_COMPLIANCE.md",
		},
		"dpa": map[string]any{
			"current_version":  currentDPAVersion,
			"accepted":         dpaVersion != nil,
			"accepted_version": dpaVersion,
			"signatory":        signatory,
			"accepted_at":      acceptedAt,
			"documentation":    "docs/DPA.md",
		},
		"subprocessors": map[string]any{
			"active":        subprocessors,
			"documentation": "docs/SUBPROCESSORS.md",
			"endpoint":      "/api/v1/compliance/subprocessors",
		},
		"dsar": map[string]any{"pending": pending, "completed": completed},
		"controls": []map[string]any{
			{"key": "tenant_isolation", "label": "Tenant isolation and server-side RBAC", "status": "implemented"},
			{"key": "audit_log", "label": "Audit log for staff, buyer and support actions", "status": "implemented"},
			{"key": "impersonation", "label": "Time-boxed, audited platform-admin impersonation", "status": "implemented"},
			{"key": "encryption", "label": "Integration credentials and TOTP secrets encrypted at rest", "status": "implemented"},
			{"key": "retention", "label": "Automated operational retention workers", "status": "implemented"},
			{"key": "dsar", "label": "Data-subject export and erasure workflow", "status": "implemented"},
			{"key": "dpa", "label": "Tenant DPA acceptance and subprocessor disclosure", "status": "implemented"},
			{"key": "soc2_attestation", "label": "Independent SOC 2 Type II attestation", "status": "external"},
		},
	}, nil)
}

func (a *API) handleListSubprocessors(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "privacy.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name, category, purpose, location, COALESCE(website,''), COALESCE(dpa_url,''),
		       status, updated_at
		FROM subprocessors ORDER BY sort_order, name`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name, category, purpose, location, website, dpaURL, status string
		var updatedAt time.Time
		if err := rows.Scan(&id, &code, &name, &category, &purpose, &location, &website, &dpaURL,
			&status, &updatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "code": code, "name": name, "category": category,
			"purpose": purpose, "location": location, "website": website, "dpa_url": dpaURL,
			"status": status, "updated_at": updatedAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleAcceptDPA(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "privacy.manage") {
		return
	}
	var req struct {
		Version        string `json:"version"`
		SignatoryName  string `json:"signatory_name"`
		SignatoryEmail string `json:"signatory_email"`
		Accepted       bool   `json:"accepted"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.SignatoryName = strings.TrimSpace(req.SignatoryName)
	req.SignatoryEmail = strings.TrimSpace(req.SignatoryEmail)
	if req.Version == "" {
		req.Version = currentDPAVersion
	}
	if req.Version != currentDPAVersion {
		a.fail(w, r, invalid("version", "OUTDATED", "The current DPA version is "+currentDPAVersion+"."))
		return
	}
	if !req.Accepted {
		a.fail(w, r, invalid("accepted", "REQUIRED", "Confirm acceptance of the DPA."))
		return
	}
	if req.SignatoryName == "" || !strings.Contains(req.SignatoryEmail, "@") {
		a.fail(w, r, invalid("signatory_name", "REQUIRED", "Provide the signatory name and email."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var acceptedAt time.Time
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO tenant_dpa_acceptances
				(tenant_id, version, accepted_by, signatory_name, signatory_email, ip_hash)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (tenant_id, version) DO UPDATE
			SET accepted_by=EXCLUDED.accepted_by, signatory_name=EXCLUDED.signatory_name,
			    signatory_email=EXCLUDED.signatory_email, ip_hash=EXCLUDED.ip_hash,
			    accepted_at=now()
			RETURNING accepted_at`,
			tenantID, req.Version, p.User.ID, req.SignatoryName, req.SignatoryEmail,
			hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs))).Scan(&acceptedAt); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "compliance.dpa.accepted", EntityType: "dpa_acceptance",
			After:         map[string]any{"version": req.Version, "signatory": req.SignatoryName},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"version": req.Version, "accepted_at": acceptedAt, "signatory_name": req.SignatoryName,
	}, nil)
}

func (a *API) handlePlatformDPAAcceptances(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT d.id, d.tenant_id, t.display_name, d.version, d.signatory_name, d.signatory_email,
		       d.accepted_at
		FROM tenant_dpa_acceptances d
		JOIN tenants t ON t.id = d.tenant_id
		ORDER BY d.accepted_at DESC`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, tenantID, tenantName, version, signatoryName, signatoryEmail string
		var acceptedAt time.Time
		if err := rows.Scan(&id, &tenantID, &tenantName, &version, &signatoryName, &signatoryEmail,
			&acceptedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "tenant_id": tenantID, "tenant_name": tenantName,
			"version": version, "signatory_name": signatoryName, "signatory_email": signatoryEmail,
			"accepted_at": acceptedAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

// ---------------------------------------------------------------------------
// Data-subject requests
// ---------------------------------------------------------------------------

type dsarRecord struct {
	ID            string     `json:"id"`
	RequestNumber string     `json:"request_number"`
	SubjectType   string     `json:"subject_type"`
	SubjectID     string     `json:"subject_id"`
	RequestType   string     `json:"request_type"`
	Status        string     `json:"status"`
	Reason        string     `json:"reason"`
	Result        any        `json:"result,omitempty"`
	ErrorMessage  *string    `json:"error_message,omitempty"`
	RequestedBy   *string    `json:"requested_by,omitempty"`
	CompletedBy   *string    `json:"completed_by,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	CompletedAt   *time.Time `json:"completed_at,omitempty"`
}

const dsarSelect = `
	SELECT id, request_number, subject_type, subject_id::text, request_type, status, reason,
	       result, error_message, requested_by::text, completed_by::text, created_at, completed_at
	FROM data_subject_requests`

func scanDSAR(row rowScanner) (dsarRecord, error) {
	var d dsarRecord
	var raw []byte
	err := row.Scan(&d.ID, &d.RequestNumber, &d.SubjectType, &d.SubjectID, &d.RequestType, &d.Status,
		&d.Reason, &raw, &d.ErrorMessage, &d.RequestedBy, &d.CompletedBy, &d.CreatedAt, &d.CompletedAt)
	if err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &d.Result)
	}
	return d, err
}

func validDSARSubject(v string) bool {
	switch v {
	case "customer", "buyer_account", "worker", "staff_user":
		return true
	}
	return false
}

func validDSARType(v string) bool {
	return v == "export" || v == "delete" || v == "anonymise"
}

func (a *API) handleListDSAR(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "privacy.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), dsarSelect+`
		WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 200`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []dsarRecord{}
	for rows.Next() {
		d, err := scanDSAR(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, d)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleGetDSAR(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "privacy.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	d, err := scanDSAR(a.pool.QueryRow(r.Context(), dsarSelect+`
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id))
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, d, nil)
}

func (a *API) handleCreateDSAR(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "privacy.manage") {
		return
	}
	var req struct {
		SubjectType string `json:"subject_type"`
		SubjectID   string `json:"subject_id"`
		RequestType string `json:"request_type"`
		Reason      string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if !validDSARSubject(req.SubjectType) || !validDSARType(req.RequestType) {
		a.fail(w, r, invalid("subject_type", "INVALID", "Choose a valid subject type and request type."))
		return
	}
	if _, err := uuid.Parse(req.SubjectID); err != nil {
		a.fail(w, r, invalid("subject_id", "INVALID_UUID", "Subject id is invalid."))
		return
	}
	if len(strings.TrimSpace(req.Reason)) < 5 {
		a.fail(w, r, invalid("reason", "TOO_SHORT", "Give a reason of at least 5 characters."))
		return
	}
	tenantID := p.ActiveTenant.ID
	if !a.dsarSubjectExists(r, tenantID, req.SubjectType, req.SubjectID) {
		a.fail(w, r, invalid("subject_id", "NOT_FOUND", "The data subject was not found in this workspace."))
		return
	}
	var id, number string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		n, err := numbering.Next(r.Context(), tx, tenantID, "data_subject_request", "DSAR-", 5)
		if err != nil {
			return err
		}
		number = n
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO data_subject_requests
				(tenant_id, request_number, subject_type, subject_id, request_type, reason, requested_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
			tenantID, number, req.SubjectType, req.SubjectID, req.RequestType,
			strings.TrimSpace(req.Reason), p.User.ID).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "privacy.dsar.created", EntityType: "data_subject_request", EntityID: &id,
			After: map[string]any{"request_number": number, "subject_type": req.SubjectType,
				"subject_id": req.SubjectID, "request_type": req.RequestType},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	d, err := scanDSAR(a.pool.QueryRow(r.Context(), dsarSelect+`
		WHERE tenant_id=$1 AND id=$2`, tenantID, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, d, nil)
}

func (a *API) dsarSubjectExists(r *http.Request, tenantID, subjectType, subjectID string) bool {
	var exists bool
	switch subjectType {
	case "customer":
		_ = a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM customers WHERE tenant_id=$1 AND id=$2)`,
			tenantID, subjectID).Scan(&exists)
	case "buyer_account":
		_ = a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM customer_accounts WHERE tenant_id=$1 AND id=$2)`,
			tenantID, subjectID).Scan(&exists)
	case "worker":
		_ = a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM workers WHERE tenant_id=$1 AND id=$2)`,
			tenantID, subjectID).Scan(&exists)
	case "staff_user":
		_ = a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM tenant_memberships WHERE tenant_id=$1 AND user_id=$2)`,
			tenantID, subjectID).Scan(&exists)
	}
	return exists
}

func (a *API) queryMaps(ctx context.Context, sql string, args ...any) ([]map[string]any, error) {
	rows, err := a.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	fields := rows.FieldDescriptions()
	out := []map[string]any{}
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return nil, err
		}
		record := map[string]any{}
		for i, field := range fields {
			record[field.Name] = values[i]
		}
		out = append(out, record)
	}
	return out, rows.Err()
}

func (a *API) exportSubject(r *http.Request, tenantID, subjectType, subjectID string) (map[string]any, error) {
	ctx := r.Context()
	switch subjectType {
	case "customer", "buyer_account":
		customerID := subjectID
		if subjectType == "buyer_account" {
			if err := a.pool.QueryRow(ctx, `SELECT customer_id FROM customer_accounts WHERE tenant_id=$1 AND id=$2`,
				tenantID, subjectID).Scan(&customerID); err != nil {
				return nil, err
			}
		}
		customers, err := a.queryMaps(ctx, `
			SELECT id, code, name, customer_type, phone, email, gstin, status, credit_limit,
			       payment_terms_days, notes, created_at
			FROM customers WHERE tenant_id=$1 AND id=$2`, tenantID, customerID)
		if err != nil {
			return nil, err
		}
		addresses, err := a.queryMaps(ctx, `
			SELECT address_type, label, line1, line2, city, state_code, postal_code, country_code, is_default
			FROM customer_addresses WHERE tenant_id=$1 AND customer_id=$2 ORDER BY created_at`, tenantID, customerID)
		if err != nil {
			return nil, err
		}
		contacts, err := a.queryMaps(ctx, `
			SELECT name, designation, phone, email, is_primary, notes
			FROM customer_contacts WHERE tenant_id=$1 AND customer_id=$2 ORDER BY created_at`, tenantID, customerID)
		if err != nil {
			return nil, err
		}
		orders, err := a.queryMaps(ctx, `
			SELECT order_number, status, received_date, grand_total FROM sales_orders
			WHERE tenant_id=$1 AND customer_id=$2 ORDER BY created_at`, tenantID, customerID)
		if err != nil {
			return nil, err
		}
		invoices, err := a.queryMaps(ctx, `
			SELECT invoice_number, invoice_date, status, grand_total FROM sales_invoices
			WHERE tenant_id=$1 AND customer_id=$2 ORDER BY created_at`, tenantID, customerID)
		if err != nil {
			return nil, err
		}
		accounts, err := a.queryMaps(ctx, `
			SELECT id, email, display_name, status, last_login_at, created_at
			FROM customer_accounts WHERE tenant_id=$1 AND customer_id=$2`, tenantID, customerID)
		if err != nil {
			return nil, err
		}
		notes, err := a.queryMaps(ctx, `
			SELECT title, body, created_at FROM buyer_notifications
			WHERE tenant_id=$1 AND customer_id=$2 ORDER BY created_at`, tenantID, customerID)
		if err != nil {
			notes = []map[string]any{}
		}
		return map[string]any{"subject_type": subjectType, "customer": customers,
			"addresses": addresses, "contacts": contacts, "orders": orders, "invoices": invoices,
			"portal_accounts": accounts, "notifications": notes}, nil
	case "worker":
		workers, err := a.queryMaps(ctx, `
			SELECT id, worker_code, name, phone, employment_type, wage_type, rate, joining_date,
			       status, address_json, notes, created_at
			FROM workers WHERE tenant_id=$1 AND id=$2`, tenantID, subjectID)
		if err != nil {
			return nil, err
		}
		attendance, _ := a.queryMaps(ctx, `
			SELECT attendance_date, status, hours, overtime_hours, notes FROM worker_attendance
			WHERE tenant_id=$1 AND worker_id=$2 ORDER BY attendance_date`, tenantID, subjectID)
		payroll, _ := a.queryMaps(ctx, `
			SELECT pr.period_start, pr.period_end, pl.wage_type, pl.rate, pl.paid_days, pl.hours,
			       pl.overtime_hours, pl.piece_quantity, pl.amount
			FROM payroll_lines pl JOIN payroll_runs pr ON pr.id=pl.run_id
			WHERE pl.tenant_id=$1 AND pl.worker_id=$2 ORDER BY pr.period_start`, tenantID, subjectID)
		return map[string]any{"subject_type": subjectType, "worker": workers,
			"attendance": attendance, "payroll": payroll}, nil
	case "staff_user":
		users, err := a.queryMaps(ctx, `
			SELECT id, email, display_name, phone, email_verified_at, mfa_enabled, created_at
			FROM users WHERE id=$1`, subjectID)
		if err != nil {
			return nil, err
		}
		memberships, _ := a.queryMaps(ctx, `
			SELECT t.slug, t.display_name, tm.status, tm.joined_at
			FROM tenant_memberships tm JOIN tenants t ON t.id=tm.tenant_id
			WHERE tm.tenant_id=$1 AND tm.user_id=$2`, tenantID, subjectID)
		sessions, _ := a.queryMaps(ctx, `
			SELECT user_agent, created_at, last_seen_at, expires_at, revoked_at
			FROM sessions WHERE user_id=$1 ORDER BY created_at DESC LIMIT 100`, subjectID)
		auditRows, _ := a.queryMaps(ctx, `
			SELECT action, entity_type, created_at FROM audit_logs
			WHERE tenant_id=$1 AND actor_user_id=$2 ORDER BY created_at DESC LIMIT 500`, tenantID, subjectID)
		return map[string]any{"subject_type": subjectType, "user": users,
			"memberships": memberships, "sessions": sessions, "audit_trail": auditRows}, nil
	}
	return nil, nil
}

func (a *API) anonymiseSubject(r *http.Request, tenantID, subjectType, subjectID string) (map[string]any, error) {
	ctx := r.Context()
	summary := map[string]any{"subject_type": subjectType, "subject_id": subjectID,
		"action":         "anonymised",
		"retention_note": "Statutory order, invoice and payroll records are retained with identifying fields removed.",
	}
	switch subjectType {
	case "customer":
		var accountIDs []string
		rows, _ := a.pool.Query(ctx, `SELECT id FROM customer_accounts WHERE tenant_id=$1 AND customer_id=$2`,
			tenantID, subjectID)
		if rows != nil {
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err == nil {
					accountIDs = append(accountIDs, id)
				}
			}
			rows.Close()
		}
		if _, err := a.pool.Exec(ctx, `
			UPDATE customers SET name='Erased customer', phone=NULL, email=NULL, gstin=NULL, notes=NULL,
			                     version=version+1, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, subjectID); err != nil {
			return nil, err
		}
		if _, err := a.pool.Exec(ctx, `
			UPDATE customer_addresses SET line1='[redacted]', line2=NULL, city=NULL, state_code=NULL,
			       postal_code=NULL, label=NULL
			WHERE tenant_id=$1 AND customer_id=$2`, tenantID, subjectID); err != nil {
			return nil, err
		}
		if _, err := a.pool.Exec(ctx, `DELETE FROM customer_contacts WHERE tenant_id=$1 AND customer_id=$2`,
			tenantID, subjectID); err != nil {
			return nil, err
		}
		if _, err := a.pool.Exec(ctx, `
			UPDATE customer_accounts SET email='erased+' || id::text || '@invalid.local',
			       display_name='Erased buyer', status='disabled', password_hash='erased'
			WHERE tenant_id=$1 AND customer_id=$2`, tenantID, subjectID); err != nil {
			return nil, err
		}
		for _, accountID := range accountIDs {
			_, _ = a.pool.Exec(ctx, `UPDATE customer_sessions SET revoked_at=now() WHERE account_id=$1`, accountID)
		}
		summary["erased"] = map[string]any{"customer": true, "addresses": true, "contacts": true,
			"portal_accounts": len(accountIDs)}
	case "buyer_account":
		var customerID string
		if err := a.pool.QueryRow(ctx, `SELECT customer_id FROM customer_accounts WHERE tenant_id=$1 AND id=$2`,
			tenantID, subjectID).Scan(&customerID); err != nil {
			return nil, err
		}
		if _, err := a.pool.Exec(ctx, `
			UPDATE customer_accounts SET email='erased+' || id::text || '@invalid.local',
			       display_name='Erased buyer', status='disabled', password_hash='erased'
			WHERE tenant_id=$1 AND id=$2`, tenantID, subjectID); err != nil {
			return nil, err
		}
		_, _ = a.pool.Exec(ctx, `UPDATE customer_sessions SET revoked_at=now() WHERE account_id=$1`, subjectID)
		summary["erased"] = map[string]any{"portal_account": true, "customer_id": customerID,
			"note": "The linked supplier customer record is unchanged; file a customer request to erase it."}
	case "worker":
		if _, err := a.pool.Exec(ctx, `
			UPDATE workers SET name='Erased worker', phone=NULL, address_json='{}'::jsonb, notes=NULL,
			                   status='inactive', pin_hash=NULL, version=version+1, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, subjectID); err != nil {
			return nil, err
		}
		_, _ = a.pool.Exec(ctx, `UPDATE worker_attendance SET notes=NULL WHERE tenant_id=$1 AND worker_id=$2`, tenantID, subjectID)
		summary["erased"] = map[string]any{"worker": true, "attendance": true, "payroll": "retained"}
	case "staff_user":
		if _, err := a.pool.Exec(ctx, `
			UPDATE users SET email='erased+' || id::text || '@invalid.local', display_name='Erased user',
			                 phone=NULL, avatar_url=NULL
			WHERE id=$1`, subjectID); err != nil {
			return nil, err
		}
		if _, err := a.pool.Exec(ctx, `
			UPDATE tenant_memberships SET status='suspended' WHERE tenant_id=$1 AND user_id=$2`,
			tenantID, subjectID); err != nil {
			return nil, err
		}
		if _, err := a.pool.Exec(ctx, `UPDATE sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL`,
			subjectID); err != nil {
			return nil, err
		}
		summary["erased"] = map[string]any{"user": true, "membership": "suspended", "sessions": "revoked",
			"audit_trail": "retained"}
	}
	return summary, nil
}

func (a *API) handleExecuteDSAR(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "privacy.manage") {
		return
	}
	tenantID := p.ActiveTenant.ID
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	d, err := scanDSAR(a.pool.QueryRow(r.Context(), dsarSelect+`
		WHERE tenant_id=$1 AND id=$2`, tenantID, id))
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if d.Status != "pending" {
		writeError(w, r, http.StatusConflict, "DSAR_ALREADY_COMPLETED", "This request has already been processed.")
		return
	}
	if d.SubjectType == "staff_user" && d.SubjectID == p.User.ID {
		writeError(w, r, http.StatusConflict, "DSAR_SELF", "You cannot erase or export your own staff account through this workflow.")
		return
	}
	var result map[string]any
	if d.RequestType == "export" {
		result, err = a.exportSubject(r, tenantID, d.SubjectType, d.SubjectID)
	} else {
		result, err = a.anonymiseSubject(r, tenantID, d.SubjectType, d.SubjectID)
	}
	if err != nil {
		_, _ = a.pool.Exec(r.Context(), `
			UPDATE data_subject_requests SET status='rejected', error_message=$3, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, err.Error())
		a.fail(w, r, err)
		return
	}
	raw, _ := json.Marshal(result)
	action := "privacy.dsar.exported"
	if d.RequestType != "export" {
		action = "privacy.dsar.erased"
	}
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE data_subject_requests
			SET status='completed', result=$3, completed_by=$4, completed_at=now(), updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, raw, p.User.ID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: action, EntityType: "data_subject_request", EntityID: &id,
			After: map[string]any{"request_number": d.RequestNumber, "subject_type": d.SubjectType,
				"request_type": d.RequestType},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	updated, err := scanDSAR(a.pool.QueryRow(r.Context(), dsarSelect+`
		WHERE tenant_id=$1 AND id=$2`, tenantID, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, updated, nil)
}
