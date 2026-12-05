package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/sewio/sewio/internal/identity"
)

var integrationProviders = map[string]map[string]bool{
	"payment":      {"razorpay": true, "stripe": true, "paypal": true},
	"calendar":     {"google_calendar": true, "outlook_calendar": true, "ical": true},
	"notification": {"webhook": true, "whatsapp": true},
	"accounting":   {"zoho_books": true, "quickbooks": true},
	"logistics":    {"shiprocket": true, "delhivery": true, "generic": true},
	"commerce":     {"shopify": true, "woocommerce": true},
}

type tenantIntegration struct {
	ID            string          `json:"id"`
	Category      string          `json:"category"`
	Provider      string          `json:"provider"`
	Enabled       bool            `json:"enabled"`
	Config        json.RawMessage `json:"config"`
	Updated       string          `json:"updated_at"`
	LastCheckedAt *string         `json:"last_checked_at,omitempty"`
	StatusMessage *string         `json:"status_message,omitempty"`
}

// encodeIntegrationConfig seals credentials before they reach the database.
func (a *API) encodeIntegrationConfig(config map[string]any) ([]byte, error) {
	raw, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	sealed, err := a.sealer.Seal(raw)
	if err != nil {
		return nil, err
	}
	if a.sealer == nil {
		return raw, nil
	}
	return json.Marshal(sealed)
}

// decodeIntegrationConfig opens sealed credentials and tolerates legacy plaintext.
func (a *API) decodeIntegrationConfig(raw []byte) (map[string]any, error) {
	var sealed string
	if err := json.Unmarshal(raw, &sealed); err == nil && strings.HasPrefix(sealed, "enc:v1:") {
		plain, err := a.sealer.Open([]byte(sealed))
		if err != nil {
			return nil, err
		}
		raw = plain
	}
	var config map[string]any
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, err
	}
	if config == nil {
		config = map[string]any{}
	}
	return config, nil
}

func (a *API) handleListIntegrations(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, category, provider, enabled, config, updated_at::text,
		       last_checked_at::text, status_message
		FROM tenant_integrations WHERE tenant_id=$1 ORDER BY category, provider`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []tenantIntegration{}
	for rows.Next() {
		var item tenantIntegration
		if err := rows.Scan(&item.ID, &item.Category, &item.Provider, &item.Enabled, &item.Config, &item.Updated,
			&item.LastCheckedAt, &item.StatusMessage); err != nil {
			a.fail(w, r, err)
			return
		}
		config, err := a.decodeIntegrationConfig(item.Config)
		if err != nil {
			config = map[string]any{}
			message := "Credentials could not be decrypted with the configured key."
			item.StatusMessage = &message
		}
		item.Config, _ = json.Marshal(config)
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleSaveIntegration(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	category := strings.ToLower(strings.TrimSpace(r.PathValue("category")))
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if providers, ok := integrationProviders[category]; !ok || !providers[provider] {
		a.fail(w, r, invalid("provider", "INVALID", "This integration provider is not supported."))
		return
	}
	var req struct {
		Enabled bool           `json:"enabled"`
		Config  map[string]any `json:"config"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Config == nil {
		req.Config = map[string]any{}
	}
	if category == "calendar" && provider == "ical" {
		token, err := a.ensureCalendarFeedToken(r.Context(), p.ActiveTenant.ID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		req.Config["feed_token"] = token
	}
	publicConfig, err := json.Marshal(req.Config)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	storedConfig, err := a.encodeIntegrationConfig(req.Config)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var item tenantIntegration
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO tenant_integrations (tenant_id, category, provider, enabled, config)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (tenant_id, category, provider) DO UPDATE
		SET enabled=EXCLUDED.enabled, config=EXCLUDED.config, updated_at=now()
		RETURNING id, category, provider, enabled, updated_at::text`,
		p.ActiveTenant.ID, category, provider, req.Enabled, storedConfig,
	).Scan(&item.ID, &item.Category, &item.Provider, &item.Enabled, &item.Updated)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	item.Config = publicConfig
	writeData(w, http.StatusOK, item, nil)
}

func (a *API) handleDeleteIntegration(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	category := strings.ToLower(strings.TrimSpace(r.PathValue("category")))
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM tenant_integrations WHERE tenant_id=$1 AND category=$2 AND provider=$3`,
		p.ActiveTenant.ID, category, provider)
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
