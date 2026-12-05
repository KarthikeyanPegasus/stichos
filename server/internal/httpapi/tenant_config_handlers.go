package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

var allowedTenantPreferences = map[string]string{
	"production.default_location_id":    "uuid",
	"production.default_work_center_id": "uuid",
	"production.default_route_id":       "uuid",
	"production.shift_schedule":         "string",
	"production.entry_requires_worker":  "bool",
	"billing.invoice_terms":             "string",
	"billing.invoice_footer":            "string",
	"gst.state_code":                    "string",
	"gst.einvoice_provider":             "string",
	"gst.einvoice_client_id":            "string",
	"gst.einvoice_client_secret":        "string",
	"gst.eway_provider":                 "string",
	"gst.eway_api_key":                  "string",
	"gst.callback_secret":               "string",
	"notifications.digest":              "enum:daily,weekly,never",
	"ui.locale":                         "enum:en,hi,ta,gu",
	"tax.regime":                        "enum:india_gst,uae_vat,uk_vat,eu_vat,us_sales_tax,no_tax",
	"inventory.variance_threshold":      "string",
}

func (a *API) handleGetTenantPreferences(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT key, value FROM tenant_settings WHERE tenant_id=$1 ORDER BY key`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := map[string]any{}
	for rows.Next() {
		var key string
		var raw []byte
		if err := rows.Scan(&key, &raw); err != nil {
			a.fail(w, r, err)
			return
		}
		var value any
		_ = json.Unmarshal(raw, &value)
		out[key] = value
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleUpdateTenantPreferences(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req map[string]any
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req) == 0 {
		a.fail(w, r, invalid("preferences", "REQUIRED", "Provide at least one preference."))
		return
	}
	tenantID := p.ActiveTenant.ID
	for key, value := range req {
		kind, ok := allowedTenantPreferences[key]
		if !ok {
			a.fail(w, r, invalid(key, "UNKNOWN", "Unknown tenant preference."))
			return
		}
		switch {
		case kind == "bool":
			if _, ok := value.(bool); !ok {
				a.fail(w, r, invalid(key, "INVALID", key+" must be true or false."))
				return
			}
		case kind == "uuid":
			if stringValue, ok := value.(string); !ok || stringValue == "" {
				a.fail(w, r, invalid(key, "INVALID", key+" must be a UUID or empty."))
				return
			} else if stringValue != "" {
				if _, err := uuid.Parse(stringValue); err != nil {
					a.fail(w, r, invalid(key, "INVALID", key+" must be a valid UUID."))
					return
				}
			}
		case strings.HasPrefix(kind, "enum:"):
			stringValue, ok := value.(string)
			if !ok {
				a.fail(w, r, invalid(key, "INVALID", key+" is invalid."))
				return
			}
			valid := false
			for _, option := range strings.Split(strings.TrimPrefix(kind, "enum:"), ",") {
				if stringValue == option {
					valid = true
				}
			}
			if !valid {
				a.fail(w, r, invalid(key, "INVALID", key+" is not a valid option."))
				return
			}
		default:
			if _, ok := value.(string); !ok {
				a.fail(w, r, invalid(key, "INVALID", key+" must be a string."))
				return
			}
		}
	}
	for key, value := range req {
		raw, _ := json.Marshal(value)
		if _, err := a.pool.Exec(r.Context(), `
			INSERT INTO tenant_settings (tenant_id, key, value, updated_by, updated_at)
			VALUES ($1,$2,$3,$4,now())
			ON CONFLICT (tenant_id, key)
			DO UPDATE SET value=EXCLUDED.value, updated_by=EXCLUDED.updated_by, updated_at=now()`,
			tenantID, key, raw, p.User.ID); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}

func (a *API) tenantPreferenceString(r *http.Request, tenantID, key string) string {
	var raw []byte
	if err := a.pool.QueryRow(r.Context(), `SELECT value FROM tenant_settings WHERE tenant_id=$1 AND key=$2`,
		tenantID, key).Scan(&raw); err != nil {
		return ""
	}
	var value string
	_ = json.Unmarshal(raw, &value)
	return value
}

func (a *API) tenantPreferenceBool(r *http.Request, tenantID, key string, fallback bool) bool {
	var raw []byte
	if err := a.pool.QueryRow(r.Context(), `SELECT value FROM tenant_settings WHERE tenant_id=$1 AND key=$2`,
		tenantID, key).Scan(&raw); err != nil {
		return fallback
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return fallback
	}
	return value
}

type numberingConfig struct {
	DocumentType string `json:"document_type"`
	Prefix       string `json:"prefix"`
	Suffix       string `json:"suffix"`
	NextNumber   int64  `json:"next_number"`
	Padding      int    `json:"padding"`
	ResetPolicy  string `json:"reset_policy"`
	FiscalPeriod string `json:"fiscal_period"`
	UpdatedAt    string `json:"updated_at"`
}

func (a *API) handleListNumbering(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT document_type, prefix, suffix, next_number, padding, reset_policy, fiscal_period, updated_at::text
		FROM document_sequences WHERE tenant_id=$1 ORDER BY document_type`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []numberingConfig{}
	for rows.Next() {
		var cfg numberingConfig
		if err := rows.Scan(&cfg.DocumentType, &cfg.Prefix, &cfg.Suffix, &cfg.NextNumber,
			&cfg.Padding, &cfg.ResetPolicy, &cfg.FiscalPeriod, &cfg.UpdatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, cfg)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleUpdateNumbering(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	documentType := strings.TrimSpace(r.PathValue("documentType"))
	if documentType == "" || len(documentType) > 40 {
		a.fail(w, r, invalid("document_type", "REQUIRED", "Document type is required."))
		return
	}
	var req struct {
		Prefix      string `json:"prefix"`
		Suffix      string `json:"suffix"`
		Padding     int    `json:"padding"`
		ResetPolicy string `json:"reset_policy"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Prefix = strings.TrimSpace(req.Prefix)
	req.Suffix = strings.TrimSpace(req.Suffix)
	if len(req.Prefix) > 20 || len(req.Suffix) > 20 {
		a.fail(w, r, invalid("prefix", "TOO_LONG", "Prefix and suffix must be 20 characters or fewer."))
		return
	}
	if req.Padding == 0 {
		req.Padding = 5
	}
	if req.Padding < 1 || req.Padding > 10 {
		a.fail(w, r, invalid("padding", "OUT_OF_RANGE", "Padding must be between 1 and 10."))
		return
	}
	if req.ResetPolicy == "" {
		req.ResetPolicy = "never"
	}
	switch req.ResetPolicy {
	case "never", "yearly", "monthly":
	default:
		a.fail(w, r, invalid("reset_policy", "INVALID", "Reset policy must be never, yearly or monthly."))
		return
	}
	tenantID := p.ActiveTenant.ID
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO document_sequences
			(tenant_id, document_type, prefix, suffix, padding, reset_policy, next_number)
		VALUES ($1,$2,$3,$4,$5,$6,0)
		ON CONFLICT (tenant_id, document_type, fiscal_period)
		DO UPDATE SET prefix=EXCLUDED.prefix, suffix=EXCLUDED.suffix,
		              padding=EXCLUDED.padding, reset_policy=EXCLUDED.reset_policy,
		              updated_at=now()`,
		tenantID, documentType, req.Prefix, req.Suffix, req.Padding, req.ResetPolicy); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated", "document_type": documentType}, nil)
}

func (a *API) handleUpdateWorkCenter(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Name           string `json:"name"`
		CapacityPerDay string `json:"capacity_per_day"`
		CapacityUnit   string `json:"capacity_unit"`
		Status         string `json:"status"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		a.fail(w, r, invalid("name", "REQUIRED", "Work center name is required."))
		return
	}
	capacity := "0"
	if strings.TrimSpace(req.CapacityPerDay) != "" {
		d, err := parseDecimal(req.CapacityPerDay, "capacity_per_day", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		capacity = d.String()
	}
	if req.CapacityUnit == "" {
		req.CapacityUnit = "pcs"
	}
	if req.Status == "" {
		req.Status = "active"
	}
	if req.Status != "active" && req.Status != "inactive" {
		a.fail(w, r, invalid("status", "INVALID", "Status must be active or inactive."))
		return
	}
	tenantID := p.ActiveTenant.ID
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE work_centers SET name=$3, capacity_per_day=$4, capacity_unit=$5, status=$6, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`,
		tenantID, id, strings.TrimSpace(req.Name), capacity, req.CapacityUnit, req.Status)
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
		Action: "work_center.updated", EntityType: "work_center", EntityID: &id,
		After:         map[string]any{"name": req.Name, "capacity_per_day": capacity, "status": req.Status},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}

func (a *API) handleDeleteWorkCenter(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.delete") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM work_centers WHERE tenant_id=$1 AND id=$2
		  AND NOT EXISTS (SELECT 1 FROM production_route_stages prs
		                  WHERE prs.tenant_id=$1 AND prs.work_center_id=$2)`, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, invalid("work_center", "IN_USE_OR_MISSING",
			"Work center was not found or is used by a route."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
