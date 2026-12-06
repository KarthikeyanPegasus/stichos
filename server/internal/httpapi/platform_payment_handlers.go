package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/integrations"
)

type platformPaymentProvider struct {
	Provider         string `json:"provider"`
	Enabled          bool   `json:"enabled"`
	KeyID            string `json:"key_id"`
	KeySecretSet     bool   `json:"key_secret_set"`
	WebhookSecretSet bool   `json:"webhook_secret_set"`
	WebhookURL       string `json:"webhook_url"`
	UpdatedAt        string `json:"updated_at,omitempty"`
	StatusMessage    string `json:"status_message,omitempty"`
}

func (a *API) platformPaymentConfig(ctx context.Context, provider string) (map[string]any, bool, error) {
	var raw []byte
	var enabled bool
	err := a.pool.QueryRow(ctx, `
		SELECT config, enabled FROM platform_payment_providers WHERE provider=$1`, provider).
		Scan(&raw, &enabled)
	if err != nil {
		return nil, false, err
	}
	config, err := a.decodeIntegrationConfig(raw)
	if err != nil {
		return nil, enabled, err
	}
	return config, enabled, nil
}

func (a *API) platformPaymentView(config map[string]any, enabled bool, updated time.Time, provider string) platformPaymentProvider {
	return platformPaymentProvider{
		Provider:         provider,
		Enabled:          enabled,
		KeyID:            stringConfig(config, "key_id"),
		KeySecretSet:     stringConfig(config, "key_secret") != "",
		WebhookSecretSet: stringConfig(config, "webhook_secret") != "",
		WebhookURL:       strings.TrimRight(a.cfg.FrontendURL, "/") + "/api/v1/webhooks/payments/" + provider,
		UpdatedAt:        updated.UTC().Format(time.RFC3339),
	}
}

func stringConfig(config map[string]any, key string) string {
	value, _ := config[key].(string)
	return strings.TrimSpace(value)
}

func (a *API) handlePlatformGetPaymentProvider(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if provider != "razorpay" {
		a.fail(w, r, errNotFound)
		return
	}
	var raw []byte
	var enabled bool
	var updated time.Time
	if err := a.pool.QueryRow(r.Context(), `
		SELECT config, enabled, updated_at FROM platform_payment_providers WHERE provider=$1`, provider).
		Scan(&raw, &enabled, &updated); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeData(w, http.StatusOK, platformPaymentProvider{
				Provider:   provider,
				WebhookURL: strings.TrimRight(a.cfg.FrontendURL, "/") + "/api/v1/webhooks/payments/" + provider,
			}, nil)
			return
		}
		a.fail(w, r, err)
		return
	}
	config, err := a.decodeIntegrationConfig(raw)
	if err != nil {
		view := a.platformPaymentView(map[string]any{}, enabled, updated, provider)
		view.StatusMessage = "Credentials could not be decrypted with the configured key."
		writeData(w, http.StatusOK, view, nil)
		return
	}
	writeData(w, http.StatusOK, a.platformPaymentView(config, enabled, updated, provider), nil)
}

func (a *API) handlePlatformSavePaymentProvider(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if provider != "razorpay" {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Enabled       bool   `json:"enabled"`
		KeyID         string `json:"key_id"`
		KeySecret     string `json:"key_secret"`
		WebhookSecret string `json:"webhook_secret"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}

	existing := map[string]any{}
	var raw []byte
	if err := a.pool.QueryRow(r.Context(), `
		SELECT config FROM platform_payment_providers WHERE provider=$1`, provider).Scan(&raw); err == nil {
		if config, decodeErr := a.decodeIntegrationConfig(raw); decodeErr == nil {
			existing = config
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		a.fail(w, r, err)
		return
	}

	if value := strings.TrimSpace(req.KeyID); value != "" {
		existing["key_id"] = value
	}
	if value := strings.TrimSpace(req.KeySecret); value != "" {
		existing["key_secret"] = value
	}
	if value := strings.TrimSpace(req.WebhookSecret); value != "" {
		existing["webhook_secret"] = value
	}
	if req.Enabled {
		switch {
		case stringConfig(existing, "key_id") == "":
			a.fail(w, r, invalid("key_id", "REQUIRED", "Razorpay Key ID is required when Razorpay is enabled."))
			return
		case stringConfig(existing, "key_secret") == "":
			a.fail(w, r, invalid("key_secret", "REQUIRED", "Razorpay Key Secret is required when Razorpay is enabled."))
			return
		case stringConfig(existing, "webhook_secret") == "":
			a.fail(w, r, invalid("webhook_secret", "REQUIRED", "Razorpay webhook secret is required to activate plans after payment."))
			return
		}
	}

	stored, err := a.encodeIntegrationConfig(existing)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var updated time.Time
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO platform_payment_providers (provider, enabled, config, updated_at)
		VALUES ($1,$2,$3,now())
		ON CONFLICT (provider) DO UPDATE
		SET enabled=EXCLUDED.enabled, config=EXCLUDED.config, updated_at=now()
		RETURNING updated_at`, provider, req.Enabled, stored).Scan(&updated); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, a.platformPaymentView(existing, req.Enabled, updated, provider), nil)
}

func (a *API) handlePlatformTestPaymentProvider(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if provider != "razorpay" {
		a.fail(w, r, errNotFound)
		return
	}
	config, enabled, err := a.platformPaymentConfig(r.Context(), provider)
	if err != nil || !enabled {
		a.fail(w, r, invalid("provider", "NOT_CONFIGURED", "Save and enable Razorpay first."))
		return
	}
	if err := integrations.Test(r.Context(), provider, config); err != nil {
		a.fail(w, r, invalid("provider", "CONNECTION_FAILED", err.Error()))
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "ok"}, nil)
}
