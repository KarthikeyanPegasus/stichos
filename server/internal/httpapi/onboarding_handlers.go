package httpapi

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

type address struct {
	Line1      string `json:"line1,omitempty"`
	Line2      string `json:"line2,omitempty"`
	City       string `json:"city,omitempty"`
	State      string `json:"state,omitempty"`
	PostalCode string `json:"postal_code,omitempty"`
	Country    string `json:"country,omitempty"`
}

type bankDetails struct {
	BankName      string `json:"bank_name,omitempty"`
	AccountName   string `json:"account_name,omitempty"`
	AccountNumber string `json:"account_number,omitempty"`
	IFSC          string `json:"ifsc,omitempty"`
	Branch        string `json:"branch,omitempty"`
}

type businessProfileUpsert struct {
	BusinessName     string      `json:"business_name"`
	LegalName        string      `json:"legal_name"`
	BusinessType     string      `json:"business_type"`
	Phone            string      `json:"phone"`
	Email            string      `json:"email"`
	Website          string      `json:"website"`
	GSTIN            string      `json:"gstin"`
	PAN              string      `json:"pan"`
	Address          address     `json:"address"`
	BankDetails      bankDetails `json:"bank_details"`
	InvoiceFooter    string      `json:"invoice_footer"`
	LogoAttachmentID string      `json:"logo_attachment_id"`
}

var (
	gstinPattern = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][0-9A-Z]Z[0-9A-Z]$`)
	panPattern   = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
)

func (a *API) handleBusinessProfile(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	if r.Method == http.MethodGet {
		if !p.Can("settings.view") && !p.Can("onboarding.view") {
			writeError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
			return
		}
		profile, err := a.loadBusinessProfile(r, p.ActiveTenant.ID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeData(w, http.StatusOK, profile, nil)
		return
	}

	if !requirePermission(w, r, p, "onboarding.manage") {
		return
	}
	var req businessProfileUpsert
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.BusinessName = strings.TrimSpace(req.BusinessName)
	if req.BusinessName == "" {
		a.fail(w, r, invalid("business_name", "REQUIRED", "Business name is required."))
		return
	}
	if len(req.BusinessName) > 200 || len(req.LegalName) > 200 || len(req.Phone) > 32 ||
		len(req.Email) > 254 || len(req.Website) > 255 {
		a.fail(w, r, invalid("business_profile", "TOO_LONG", "One or more business profile fields exceed their maximum length."))
		return
	}
	switch req.BusinessType {
	case "", "manufacturing", "job_work", "trading", "mixed":
	default:
		a.fail(w, r, invalid("business_type", "INVALID", "Business type must be manufacturing, job_work, trading or mixed."))
		return
	}
	if req.BusinessType == "" {
		req.BusinessType = "manufacturing"
	}
	req.GSTIN = strings.ToUpper(strings.TrimSpace(req.GSTIN))
	if req.GSTIN != "" && !gstinPattern.MatchString(req.GSTIN) {
		a.fail(w, r, invalid("gstin", "INVALID_FORMAT", "GSTIN must be a valid 15-character identifier."))
		return
	}
	req.PAN = strings.ToUpper(strings.TrimSpace(req.PAN))
	if req.PAN != "" && !panPattern.MatchString(req.PAN) {
		a.fail(w, r, invalid("pan", "INVALID_FORMAT", "PAN must be a valid 10-character identifier."))
		return
	}

	addressJSON, _ := json.Marshal(req.Address)
	bankJSON, _ := json.Marshal(req.BankDetails)
	tenantID := p.ActiveTenant.ID

	var logoObjectKey *string
	if strings.TrimSpace(req.LogoAttachmentID) != "" {
		if _, err := uuid.Parse(req.LogoAttachmentID); err != nil {
			a.fail(w, r, invalid("logo_attachment_id", "INVALID", "Logo attachment id must be a UUID."))
			return
		}
		var key, mimeType string
		if err := a.pool.QueryRow(r.Context(), `
			SELECT object_key, mime_type FROM attachments WHERE tenant_id = $1 AND id = $2`,
			tenantID, req.LogoAttachmentID).Scan(&key, &mimeType); err != nil {
			a.fail(w, r, invalid("logo_attachment_id", "NOT_FOUND", "Logo attachment was not found."))
			return
		}
		if !strings.HasPrefix(mimeType, "image/") {
			a.fail(w, r, invalid("logo_attachment_id", "INVALID_TYPE", "Upload an image for the logo."))
			return
		}
		logoObjectKey = &key
	}

	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var before json.RawMessage
		_ = tx.QueryRow(r.Context(), `
			SELECT to_jsonb(t) FROM tenant_business_profiles t WHERE tenant_id = $1`, tenantID).Scan(&before)

		_, err := tx.Exec(r.Context(), `
			INSERT INTO tenant_business_profiles
				(tenant_id, business_name, legal_name, business_type, phone, email, website,
				 gstin, pan, address_json, bank_details_json, invoice_footer, logo_object_key)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
			ON CONFLICT (tenant_id) DO UPDATE SET
				business_name = EXCLUDED.business_name,
				legal_name = EXCLUDED.legal_name,
				business_type = EXCLUDED.business_type,
				phone = EXCLUDED.phone,
				email = EXCLUDED.email,
				website = EXCLUDED.website,
				gstin = EXCLUDED.gstin,
				pan = EXCLUDED.pan,
				address_json = EXCLUDED.address_json,
				bank_details_json = EXCLUDED.bank_details_json,
				invoice_footer = EXCLUDED.invoice_footer,
				logo_object_key = EXCLUDED.logo_object_key,
				updated_at = now()`,
			tenantID, req.BusinessName, nullIfEmpty(req.LegalName), req.BusinessType,
			nullIfEmpty(req.Phone), nullIfEmpty(req.Email), nullIfEmpty(req.Website),
			nullIfEmpty(req.GSTIN), nullIfEmpty(req.PAN), addressJSON, bankJSON,
			nullIfEmpty(req.InvoiceFooter), logoObjectKey)
		if err != nil {
			return err
		}

		if _, err := tx.Exec(r.Context(), `
			UPDATE tenants SET display_name = $2,
			       legal_name = CASE WHEN $3 = '' THEN legal_name ELSE $3 END
			WHERE id = $1`, tenantID, req.BusinessName, req.LegalName); err != nil {
			return err
		}

		if _, err := tx.Exec(r.Context(), `
			UPDATE onboarding_progress
			SET status = CASE WHEN status = 'not_started' THEN 'in_progress' ELSE status END,
			    steps = jsonb_set(steps, '{business_profile}', 'true'::jsonb, true)
			WHERE tenant_id = $1`, tenantID); err != nil {
			return err
		}

		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID:      &tenantID,
			ActorUserID:   &p.User.ID,
			Action:        "onboarding.business_profile.updated",
			EntityType:    "tenant_business_profile",
			EntityID:      &tenantID,
			Before:        before,
			After:         req,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}

	profile, err := a.loadBusinessProfile(r, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, profile, nil)
}

func (a *API) loadBusinessProfile(r *http.Request, tenantID string) (map[string]any, error) {
	var (
		businessName, businessType                                  string
		legalName, phone, email, website, gstin, pan, invoiceFooter *string
		logoAttachmentID, logoObjectKey                             *string
		addressRaw, bankRaw                                         []byte
		updatedAt                                                   time.Time
	)
	err := a.pool.QueryRow(r.Context(), `
		SELECT t.business_name, t.legal_name, t.business_type, t.phone, t.email, t.website,
		       t.gstin, t.pan, t.invoice_footer, t.address_json, t.bank_details_json, t.updated_at,
		       a.id, t.logo_object_key
		FROM tenant_business_profiles t
		LEFT JOIN attachments a ON a.tenant_id = t.tenant_id AND a.object_key = t.logo_object_key
		WHERE t.tenant_id = $1`, tenantID,
	).Scan(&businessName, &legalName, &businessType, &phone, &email, &website,
		&gstin, &pan, &invoiceFooter, &addressRaw, &bankRaw, &updatedAt,
		&logoAttachmentID, &logoObjectKey)
	if err != nil {
		return nil, err
	}
	var logoURL *string
	if logoAttachmentID != nil {
		url := "/api/v1/attachments/" + *logoAttachmentID + "/download"
		logoURL = &url
	}
	var addr, bank any
	_ = json.Unmarshal(addressRaw, &addr)
	_ = json.Unmarshal(bankRaw, &bank)
	return map[string]any{
		"business_name":      businessName,
		"legal_name":         legalName,
		"business_type":      businessType,
		"phone":              phone,
		"email":              email,
		"website":            website,
		"gstin":              gstin,
		"pan":                pan,
		"invoice_footer":     invoiceFooter,
		"address":            addr,
		"bank_details":       bank,
		"logo_attachment_id": logoAttachmentID,
		"logo_url":           logoURL,
		"updated_at":         updatedAt,
	}, nil
}

func (a *API) handleOnboardingStatus(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	if !p.Can("onboarding.view") && !p.Can("settings.view") {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
		return
	}
	tenantID := p.ActiveTenant.ID

	var status string
	var stepsRaw []byte
	var completedAt *string
	err := a.pool.QueryRow(r.Context(), `
		SELECT status, steps, completed_at::text FROM onboarding_progress WHERE tenant_id = $1`, tenantID,
	).Scan(&status, &stepsRaw, &completedAt)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	steps := map[string]bool{}
	_ = json.Unmarshal(stepsRaw, &steps)

	var businessName *string
	_ = a.pool.QueryRow(r.Context(), `
		SELECT business_name FROM tenant_business_profiles WHERE tenant_id = $1`, tenantID).Scan(&businessName)

	var locationCount int
	_ = a.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM tenant_locations WHERE tenant_id = $1`, tenantID).Scan(&locationCount)

	// The wizard has five first-class steps; optional catalogue import and team
	// invitation are tracked separately and do not block activation.
	checklist := []map[string]any{
		{"key": "business_profile", "label": "Business profile", "required": true, "complete": steps["business_profile"] || businessName != nil},
		{"key": "locations", "label": "Locations and workshops", "required": true, "complete": steps["locations"] || locationCount > 0},
		{"key": "numbering", "label": "Document numbering", "required": false, "complete": steps["numbering"]},
		{"key": "catalogue", "label": "Customers, products and materials", "required": false, "complete": steps["catalogue"]},
		{"key": "team", "label": "Invite your team", "required": false, "complete": steps["team"]},
	}
	done := 0
	for _, item := range checklist {
		if item["complete"].(bool) {
			done++
		}
	}

	writeData(w, http.StatusOK, map[string]any{
		"status":             status,
		"steps":              steps,
		"checklist":          checklist,
		"completion_percent": done * 100 / len(checklist),
		"business_profile":   businessName,
		"locations_count":    locationCount,
		"completed_at":       completedAt,
	}, nil)
}

func (a *API) handleOnboardingComplete(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	if !requirePermission(w, r, p, "onboarding.manage") {
		return
	}
	tenantID := p.ActiveTenant.ID

	var businessName string
	err := a.pool.QueryRow(r.Context(), `
		SELECT business_name FROM tenant_business_profiles WHERE tenant_id = $1`, tenantID).Scan(&businessName)
	if err != nil {
		a.fail(w, r, invalid("business_profile", "REQUIRED", "Complete the business profile before activating the workspace."))
		return
	}
	var locations int
	if err := a.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM tenant_locations WHERE tenant_id = $1`, tenantID).Scan(&locations); err != nil {
		a.fail(w, r, err)
		return
	}
	if locations == 0 {
		a.fail(w, r, invalid("locations", "REQUIRED", "Add at least one workshop or warehouse before activating the workspace."))
		return
	}

	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE onboarding_progress
			SET status = 'completed', completed_at = now(),
			    steps = steps || '{"business_profile": true, "completed": true}'::jsonb
			WHERE tenant_id = $1`, tenantID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE tenants SET status = 'trial'
			WHERE id = $1 AND status = 'pending_setup'`, tenantID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, 'tenant.onboarding.completed', 'tenant', $1, $2)`,
			tenantID, map[string]any{"tenant_id": tenantID}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID:      &tenantID,
			ActorUserID:   &p.User.ID,
			Action:        "onboarding.completed",
			EntityType:    "tenant",
			EntityID:      &tenantID,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}

	writeData(w, http.StatusOK, map[string]any{"status": "completed"}, nil)
}

func (a *API) handleListLocations(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	if !p.Can("settings.view") && !p.Can("onboarding.view") {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name, location_type, address_json, is_default, status
		FROM tenant_locations WHERE tenant_id = $1 ORDER BY created_at`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var id, code, name, locationType, status string
		var addr []byte
		var isDefault bool
		if err := rows.Scan(&id, &code, &name, &locationType, &addr, &isDefault, &status); err != nil {
			a.fail(w, r, err)
			return
		}
		var a any
		_ = json.Unmarshal(addr, &a)
		out = append(out, map[string]any{
			"id": id, "code": code, "name": name, "location_type": locationType,
			"address": a, "is_default": isDefault, "status": status,
		})
	}
	writeData(w, http.StatusOK, out, nil)
}

type createLocationRequest struct {
	Code         string  `json:"code"`
	Name         string  `json:"name"`
	LocationType string  `json:"location_type"`
	Address      address `json:"address"`
	IsDefault    bool    `json:"is_default"`
}

func (a *API) handleCreateLocation(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	if !p.Can("onboarding.manage") && !p.Can("settings.manage") {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
		return
	}
	var req createLocationRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		a.fail(w, r, invalid("name", "REQUIRED", "Location name is required."))
		return
	}
	if len(req.Name) > 160 || len(req.Code) > 40 {
		a.fail(w, r, invalid("name", "TOO_LONG", "Location name must be 160 characters and code 40 characters or fewer."))
		return
	}
	if req.LocationType == "" {
		req.LocationType = "workshop"
	}
	switch req.LocationType {
	case "workshop", "warehouse", "office", "store":
	default:
		a.fail(w, r, invalid("location_type", "INVALID", "Location type must be workshop, warehouse, office or store."))
		return
	}
	addrJSON, _ := json.Marshal(req.Address)
	tenantID := p.ActiveTenant.ID
	if code := strings.TrimSpace(req.Code); code != "" {
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM tenant_locations WHERE tenant_id=$1 AND code=$2)`,
			tenantID, code).Scan(&exists); err != nil {
			a.fail(w, r, err)
			return
		}
		if exists {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A location with this code already exists.",
				fieldError{Field: "code", Code: "DUPLICATE", Message: "A location with this code already exists."})
			return
		}
	}
	if err := a.checkLocationEntitlement(r.Context(), tenantID); err != nil {
		a.fail(w, r, err)
		return
	}

	var locationID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		code := strings.TrimSpace(req.Code)
		if code == "" {
			generated, err := numbering.Next(r.Context(), tx, tenantID, "location", "LOC-", 3)
			if err != nil {
				return err
			}
			code = generated
		}
		if req.IsDefault {
			if _, err := tx.Exec(r.Context(), `
				UPDATE tenant_locations SET is_default = false WHERE tenant_id = $1`, tenantID); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO tenant_locations (tenant_id, code, name, location_type, address_json, is_default)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
			tenantID, code, req.Name, req.LocationType, addrJSON, req.IsDefault).Scan(&locationID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE onboarding_progress
			SET status = CASE WHEN status = 'not_started' THEN 'in_progress' ELSE status END,
			    steps = jsonb_set(steps, '{locations}', 'true'::jsonb, true)
			WHERE tenant_id = $1`, tenantID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID:      &tenantID,
			ActorUserID:   &p.User.ID,
			Action:        "location.created",
			EntityType:    "tenant_location",
			EntityID:      &locationID,
			After:         req,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A location with this code already exists.",
				fieldError{Field: "code", Code: "DUPLICATE", Message: "A location with this code already exists."})
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": locationID}, nil)
}

func nullIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.TrimSpace(s)
}
