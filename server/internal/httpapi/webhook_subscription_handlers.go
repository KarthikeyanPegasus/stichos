package httpapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/identity"
)

type webhookSubscription struct {
	ID            string     `json:"id"`
	URL           string     `json:"url"`
	Description   string     `json:"description"`
	EventKeys     []string   `json:"event_keys"`
	Enabled       bool       `json:"enabled"`
	FailureCount  int        `json:"failure_count"`
	LastStatus    *string    `json:"last_status,omitempty"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

func validateWebhookURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return invalid("url", "INVALID", "Webhook URL must be an absolute http(s) URL.")
	}
	return nil
}

func (a *API) handleListWebhookSubscriptions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, url, description, event_keys, enabled, failure_count, last_status,
		       last_attempt_at, created_at
		FROM webhook_subscriptions WHERE tenant_id=$1 ORDER BY created_at DESC`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []webhookSubscription{}
	for rows.Next() {
		var item webhookSubscription
		var raw []byte
		if err := rows.Scan(&item.ID, &item.URL, &item.Description, &raw, &item.Enabled,
			&item.FailureCount, &item.LastStatus, &item.LastAttemptAt, &item.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		_ = json.Unmarshal(raw, &item.EventKeys)
		if item.EventKeys == nil {
			item.EventKeys = []string{}
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateWebhookSubscription(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		URL         string   `json:"url"`
		Secret      string   `json:"secret"`
		Description string   `json:"description"`
		EventKeys   []string `json:"event_keys"`
		Enabled     bool     `json:"enabled"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	req.Secret = strings.TrimSpace(req.Secret)
	if err := validateWebhookURL(req.URL); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Secret) < 16 {
		a.fail(w, r, invalid("secret", "TOO_SHORT", "Webhook signing secret must be at least 16 characters."))
		return
	}
	sealed, err := a.sealer.Seal([]byte(req.Secret))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	keys, _ := json.Marshal(req.EventKeys)
	var id string
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO webhook_subscriptions
			(tenant_id, url, secret_sealed, description, event_keys, enabled, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		p.ActiveTenant.ID, req.URL, sealed, strings.TrimSpace(req.Description), keys,
		req.Enabled, p.User.ID).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleUpdateWebhookSubscription(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		URL         *string   `json:"url"`
		Secret      *string   `json:"secret"`
		Description *string   `json:"description"`
		EventKeys   *[]string `json:"event_keys"`
		Enabled     *bool     `json:"enabled"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var urlValue, secretSealed, description *string
	var keys []byte
	if req.URL != nil {
		value := strings.TrimSpace(*req.URL)
		if err := validateWebhookURL(value); err != nil {
			a.fail(w, r, err)
			return
		}
		urlValue = &value
	}
	if req.Secret != nil && strings.TrimSpace(*req.Secret) != "" {
		if len(strings.TrimSpace(*req.Secret)) < 16 {
			a.fail(w, r, invalid("secret", "TOO_SHORT", "Webhook signing secret must be at least 16 characters."))
			return
		}
		sealed, err := a.sealer.Seal([]byte(strings.TrimSpace(*req.Secret)))
		if err != nil {
			a.fail(w, r, err)
			return
		}
		secretSealed = &sealed
	}
	if req.Description != nil {
		description = req.Description
	}
	if req.EventKeys != nil {
		keys, _ = json.Marshal(*req.EventKeys)
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE webhook_subscriptions
		SET url=COALESCE($3, url), secret_sealed=COALESCE($4, secret_sealed),
		    description=COALESCE($5, description),
		    event_keys=CASE WHEN $6::jsonb IS NULL THEN event_keys ELSE $6::jsonb END,
		    enabled=COALESCE($7, enabled), updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, urlValue, secretSealed,
		description, keys, req.Enabled)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}

func (a *API) handleDeleteWebhookSubscription(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM webhook_subscriptions WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id)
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

func (a *API) handleListWebhookDeliveries(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, event_key, status, attempts, response_status, last_error,
		       created_at, delivered_at
		FROM webhook_deliveries WHERE tenant_id=$1 AND subscription_id=$2
		ORDER BY created_at DESC LIMIT 100`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var deliveryID, eventKey, status string
		var attempts int
		var responseStatus *int
		var lastError *string
		var createdAt time.Time
		var deliveredAt *time.Time
		if err := rows.Scan(&deliveryID, &eventKey, &status, &attempts, &responseStatus,
			&lastError, &createdAt, &deliveredAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": deliveryID, "event_key": eventKey, "status": status,
			"attempts": attempts, "response_status": responseStatus, "last_error": lastError,
			"created_at": createdAt, "delivered_at": deliveredAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleTestWebhookSubscription(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM webhook_subscriptions WHERE tenant_id=$1 AND id=$2)`,
		p.ActiveTenant.ID, id).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}
	var deliveryID string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO webhook_deliveries
			(tenant_id, subscription_id, event_key, payload, status, next_attempt_at)
		VALUES ($1,$2,'webhook.test','{"message":"Test delivery from Sewio"}', 'pending', now())
		RETURNING id`, p.ActiveTenant.ID, id).Scan(&deliveryID); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusAccepted, map[string]string{"delivery_id": deliveryID}, nil)
}
