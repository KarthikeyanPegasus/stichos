package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/integrations"
)

func (a *API) integrationConfig(ctx context.Context, tenantID, category, provider string) (map[string]any, bool, error) {
	var raw []byte
	var enabled bool
	err := a.pool.QueryRow(ctx, `
		SELECT config, enabled FROM tenant_integrations
		WHERE tenant_id=$1 AND category=$2 AND provider=$3`, tenantID, category, provider).
		Scan(&raw, &enabled)
	if err != nil {
		return nil, false, err
	}
	config, err := a.decodeIntegrationConfig(raw)
	if err != nil {
		return nil, false, err
	}
	return config, enabled, nil
}

func (a *API) markIntegrationCheck(ctx context.Context, tenantID, category, provider, message string) {
	_, _ = a.pool.Exec(ctx, `
		UPDATE tenant_integrations SET last_checked_at=now(), status_message=$4, updated_at=now()
		WHERE tenant_id=$1 AND category=$2 AND provider=$3`, tenantID, category, provider, message)
}

func (a *API) handleTestIntegration(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	category := strings.ToLower(r.PathValue("category"))
	provider := strings.ToLower(r.PathValue("provider"))
	config, _, err := a.integrationConfig(r.Context(), p.ActiveTenant.ID, category, provider)
	if err != nil {
		a.fail(w, r, invalid("integration", "NOT_FOUND", "Configure this integration first."))
		return
	}
	switch category {
	case "payment":
		if err := integrations.Test(r.Context(), provider, config); err != nil {
			a.markIntegrationCheck(r.Context(), p.ActiveTenant.ID, category, provider, "error: "+err.Error())
			a.fail(w, r, invalid("integration", "CONNECTION_FAILED", err.Error()))
			return
		}
	case "calendar":
		if provider == "google_calendar" {
			if err := integrations.TestGoogleCalendar(r.Context(), config); err != nil {
				a.markIntegrationCheck(r.Context(), p.ActiveTenant.ID, category, provider, "error: "+err.Error())
				a.fail(w, r, invalid("integration", "CONNECTION_FAILED", err.Error()))
				return
			}
		} else if provider == "ical" {
			feedURL, _ := config["feed_url"].(string)
			if feedURL == "" {
				a.fail(w, r, invalid("feed_url", "REQUIRED", "Feed URL is required."))
				return
			}
			req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, feedURL, nil)
			client := &http.Client{Timeout: 15 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				a.fail(w, r, invalid("integration", "CONNECTION_FAILED", err.Error()))
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				a.fail(w, r, invalid("integration", "CONNECTION_FAILED", fmt.Sprintf("feed returned %d", resp.StatusCode)))
				return
			}
		}
	case "accounting":
		if provider == "zoho_books" {
			if err := integrations.TestZohoBooks(r.Context(), config); err != nil {
				a.markIntegrationCheck(r.Context(), p.ActiveTenant.ID, category, provider, "error: "+err.Error())
				a.fail(w, r, invalid("integration", "CONNECTION_FAILED", err.Error()))
				return
			}
		} else if provider == "quickbooks" {
			if err := integrations.TestQuickBooks(r.Context(), config); err != nil {
				a.markIntegrationCheck(r.Context(), p.ActiveTenant.ID, category, provider, "error: "+err.Error())
				a.fail(w, r, invalid("integration", "CONNECTION_FAILED", err.Error()))
				return
			}
		}
	case "notification":
		if provider == "webhook" {
			url, _ := config["url"].(string)
			if url == "" {
				a.fail(w, r, invalid("url", "REQUIRED", "Webhook URL is required."))
				return
			}
			body, _ := json.Marshal(map[string]any{"event": "sewio.test", "message": "Sewio webhook test"})
			req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, url, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if secret, _ := config["secret"].(string); secret != "" {
				req.Header.Set("Authorization", "Bearer "+secret)
			}
			client := &http.Client{Timeout: 15 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				a.fail(w, r, invalid("integration", "CONNECTION_FAILED", err.Error()))
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				a.fail(w, r, invalid("integration", "CONNECTION_FAILED", fmt.Sprintf("webhook returned %d", resp.StatusCode)))
				return
			}
		} else if provider == "whatsapp" {
			phone, _ := config["phone_number_id"].(string)
			token, _ := config["access_token"].(string)
			if phone == "" || token == "" {
				a.fail(w, r, invalid("integration", "REQUIRED", "Phone number ID and access token are required."))
				return
			}
			url := "https://graph.facebook.com/v19.0/" + phone
			req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, url, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			client := &http.Client{Timeout: 15 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				a.fail(w, r, invalid("integration", "CONNECTION_FAILED", err.Error()))
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				a.fail(w, r, invalid("integration", "CONNECTION_FAILED", fmt.Sprintf("WhatsApp returned %d", resp.StatusCode)))
				return
			}
		}
	}
	a.markIntegrationCheck(r.Context(), p.ActiveTenant.ID, category, provider, "connected")
	writeData(w, http.StatusOK, map[string]string{"status": "connected"}, nil)
}

func (a *API) ensureCalendarFeedToken(ctx context.Context, tenantID string) (string, error) {
	var token string
	err := a.pool.QueryRow(ctx, `SELECT token FROM tenant_calendar_feeds WHERE tenant_id=$1`, tenantID).Scan(&token)
	if err == nil {
		return token, nil
	}
	token = strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = a.pool.Exec(ctx, `
		INSERT INTO tenant_calendar_feeds (tenant_id, token) VALUES ($1,$2)
		ON CONFLICT (tenant_id) DO NOTHING`, tenantID, token)
	if err != nil {
		return "", err
	}
	_ = a.pool.QueryRow(ctx, `SELECT token FROM tenant_calendar_feeds WHERE tenant_id=$1`, tenantID).Scan(&token)
	return token, nil
}

func (a *API) calendarItems(ctx context.Context, tenantID string) []integrations.CalendarItem {
	items := []integrations.CalendarItem{}
	rows, err := a.pool.Query(ctx, `
		SELECT 'order-'||o.id, 'Order '||o.order_number||' due', c.name, o.promised_delivery_date::text
		FROM sales_orders o JOIN customers c ON c.tenant_id=o.tenant_id AND c.id=o.customer_id
		WHERE o.tenant_id=$1 AND o.status NOT IN ('delivered','cancelled','closed')
		  AND o.promised_delivery_date BETWEEN CURRENT_DATE - 7 AND CURRENT_DATE + 90
		UNION ALL
		SELECT 'delivery-'||d.id, 'Delivery '||d.delivery_number, '', d.delivery_date::text
		FROM deliveries d
		WHERE d.tenant_id=$1 AND d.status <> 'cancelled'
		  AND d.delivery_date BETWEEN CURRENT_DATE - 7 AND CURRENT_DATE + 90`, tenantID)
	if err != nil {
		return items
	}
	defer rows.Close()
	for rows.Next() {
		var item integrations.CalendarItem
		if rows.Scan(&item.ID, &item.Summary, &item.Description, &item.Date) == nil {
			items = append(items, item)
		}
	}
	return items
}

func (a *API) handleSyncGoogleCalendar(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	config, enabled, err := a.integrationConfig(r.Context(), p.ActiveTenant.ID, "calendar", "google_calendar")
	if err != nil || !enabled {
		a.fail(w, r, invalid("integration", "NOT_CONFIGURED", "Enable Google Calendar first."))
		return
	}
	count, err := integrations.SyncGoogleCalendar(r.Context(), config, a.calendarItems(r.Context(), p.ActiveTenant.ID))
	if err != nil {
		a.markIntegrationCheck(r.Context(), p.ActiveTenant.ID, "calendar", "google_calendar", "sync error: "+err.Error())
		a.fail(w, r, err)
		return
	}
	a.markIntegrationCheck(r.Context(), p.ActiveTenant.ID, "calendar", "google_calendar", fmt.Sprintf("synced %d events", count))
	writeData(w, http.StatusOK, map[string]any{"synced": count}, nil)
}

func (a *API) handleCalendarFeed(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	token := strings.TrimSuffix(file, ".ics")
	var tenantID string
	var name string
	err := a.pool.QueryRow(r.Context(), `
		SELECT f.tenant_id, t.display_name FROM tenant_calendar_feeds f
		JOIN tenants t ON t.id=f.tenant_id WHERE f.token=$1`, token).Scan(&tenantID, &name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	items := a.calendarItems(r.Context(), tenantID)
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `inline; filename="sewio.ics"`)
	_, _ = w.Write([]byte(integrations.BuildICS(name, items)))
}

func (a *API) handleCreatePaymentLink(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.create") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Provider string `json:"provider"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Provider = strings.ToLower(strings.TrimSpace(req.Provider))
	if !integrationProviders["payment"][req.Provider] {
		a.fail(w, r, invalid("provider", "INVALID", "Unsupported payment provider."))
		return
	}
	config, enabled, err := a.integrationConfig(r.Context(), p.ActiveTenant.ID, "payment", req.Provider)
	if err != nil || !enabled {
		a.fail(w, r, invalid("provider", "NOT_CONFIGURED", "Enable this payment provider first."))
		return
	}
	inv, err := a.loadInvoice(r.Context(), p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	amount := decimal.RequireFromString(inv.Outstanding)
	if amount.LessThanOrEqual(decimal.Zero) {
		a.fail(w, r, invalid("invoice_id", "INVALID_STATE", "This invoice has no outstanding balance."))
		return
	}
	result, err := integrations.CreateCheckout(r.Context(), req.Provider, config, integrations.CheckoutRequest{
		InvoiceID: inv.ID, Description: "Invoice " + inv.InvoiceNumber, Amount: amount,
		Currency: inv.Currency, SuccessURL: a.cfg.FrontendURL + "/billing?payment=success",
		CancelURL: a.cfg.FrontendURL + "/billing?payment=cancelled",
	})
	if err != nil {
		a.fail(w, r, invalid("provider", "CHECKOUT_FAILED", err.Error()))
		return
	}
	var attemptID string
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO payment_attempts
			(tenant_id, invoice_id, provider, provider_order_id, amount, currency, status, checkout_url, raw, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
		p.ActiveTenant.ID, inv.ID, req.Provider, result.ProviderOrderID, amount.StringFixed(4),
		inv.Currency, result.Status, result.CheckoutURL, result.Raw, p.User.ID).Scan(&attemptID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{
		"id": attemptID, "provider": req.Provider, "provider_order_id": result.ProviderOrderID,
		"checkout_url": result.CheckoutURL, "status": result.Status,
	}, nil)
}

func (a *API) handlePaymentWebhook(w http.ResponseWriter, r *http.Request) {
	provider := strings.ToLower(r.PathValue("provider"))
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	orderID := paymentOrderIDFromPayload(provider, body)
	var tenantID, attemptID string
	var subscriptionCheckoutID, subscriptionInvoiceID, invoiceID *string
	if orderID != "" {
		_ = a.pool.QueryRow(r.Context(), `
			SELECT id, tenant_id, subscription_checkout_id, subscription_invoice_id::text, invoice_id::text
			FROM payment_attempts
			WHERE provider=$1 AND provider_order_id=$2 ORDER BY created_at DESC LIMIT 1`,
			provider, orderID).Scan(&attemptID, &tenantID, &subscriptionCheckoutID, &subscriptionInvoiceID, &invoiceID)
	}
	if tenantID == "" {
		http.Error(w, "unknown payment", http.StatusNotFound)
		return
	}
	var config map[string]any
	switch {
	case subscriptionCheckoutID != nil || subscriptionInvoiceID != nil:
		platformConfig, platformEnabled, platformErr := a.platformPaymentConfig(r.Context(), provider)
		if platformErr == nil && platformEnabled {
			config = platformConfig
		} else {
			// Legacy pending checkouts may still use a tenant-configured provider.
			tenantConfig, _, tenantErr := a.integrationConfig(r.Context(), tenantID, "payment", provider)
			if tenantErr != nil {
				http.Error(w, "provider not configured", http.StatusNotFound)
				return
			}
			config = tenantConfig
		}
	default:
		tenantConfig, _, tenantErr := a.integrationConfig(r.Context(), tenantID, "payment", provider)
		if tenantErr != nil {
			http.Error(w, "provider not configured", http.StatusNotFound)
			return
		}
		config = tenantConfig
	}
	var eventType, status string
	if provider == "paypal" {
		eventType, orderID, status, err = integrations.VerifyPayPalWebhook(r.Context(), config, r.Header, body)
	} else {
		eventType, orderID, status, err = integrations.VerifyWebhook(provider, config, r.Header, body)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	outcome := subscriptionPaymentOutcome(eventType, status)
	attemptStatus := map[string]string{"paid": "paid", "failed": "failed", "cancelled": "cancelled", "expired": "expired"}[outcome]
	if attemptStatus == "" {
		attemptStatus = "pending"
	}
	if subscriptionCheckoutID != nil && *subscriptionCheckoutID != "" {
		result, eventErr := a.applySubscriptionPaymentEvent(r.Context(), subscriptionPaymentEvent{
			TenantID: tenantID, AttemptID: attemptID, CheckoutID: *subscriptionCheckoutID,
			Provider: provider, ProviderOrderID: orderID, EventType: eventType, Status: status,
			Outcome: outcome,
			Raw:     map[string]any{"webhook_event": eventType, "provider_status": status, "outcome": outcome},
		})
		if eventErr != nil {
			a.fail(w, r, eventErr)
			return
		}
		if outcome == "paid" && subscriptionInvoiceID != nil {
			if err := a.billing.MarkInvoicePaid(r.Context(), tenantID, *subscriptionInvoiceID); err != nil {
				http.Error(w, "subscription invoice settlement failed", http.StatusInternalServerError)
				return
			}
		}
		if outcome == "paid" && invoiceID != nil {
			if err := a.settleInvoicePayment(r.Context(), tenantID, attemptID, *invoiceID, provider, orderID); err != nil {
				http.Error(w, "invoice receipt allocation failed", http.StatusInternalServerError)
				return
			}
		}
		writeData(w, http.StatusOK, map[string]any{
			"status": "processed", "checkout_status": result.CheckoutStatus,
			"activated": result.Activated, "duplicate": result.Duplicate,
			"reconciliation_required": result.ReconciliationRequired,
			"reconciliation_id":       result.ReconciliationID,
		}, nil)
		return
	}
	_, _ = a.pool.Exec(r.Context(), `
		UPDATE payment_attempts SET status=$3, raw=raw || $4::jsonb, updated_at=now() WHERE id=$1 AND tenant_id=$2`,
		attemptID, tenantID, attemptStatus, map[string]any{"webhook_event": eventType, "provider_status": status})
	if outcome == "paid" && subscriptionInvoiceID != nil {
		if err := a.billing.MarkInvoicePaid(r.Context(), tenantID, *subscriptionInvoiceID); err != nil {
			http.Error(w, "subscription invoice settlement failed", http.StatusInternalServerError)
			return
		}
	}
	if outcome == "paid" && invoiceID != nil {
		if err := a.settleInvoicePayment(r.Context(), tenantID, attemptID, *invoiceID, provider, orderID); err != nil {
			http.Error(w, "invoice receipt allocation failed", http.StatusInternalServerError)
			return
		}
	}
	writeData(w, http.StatusOK, map[string]any{"status": "processed"}, nil)
}

func subscriptionPaymentOutcome(eventType, status string) string {
	s := strings.ToLower(strings.TrimSpace(status))
	e := strings.ToLower(strings.TrimSpace(eventType))
	switch s {
	case "paid", "succeeded", "completed", "captured":
		return "paid"
	case "failed", "failure", "declined", "error":
		return "failed"
	case "cancelled", "canceled":
		return "cancelled"
	case "expired":
		return "expired"
	}
	switch e {
	case "checkout.session.completed", "payment_link.paid", "payment_link.fulfilled", "payment.captured":
		return "paid"
	}
	if strings.Contains(e, "failed") || strings.Contains(e, "payment_failed") {
		return "failed"
	}
	if strings.Contains(e, "cancel") {
		return "cancelled"
	}
	if strings.Contains(e, "expired") {
		return "expired"
	}
	return "pending"
}

func paymentOrderIDFromPayload(provider string, body []byte) string {
	var payload map[string]any
	if json.Unmarshal(body, &payload) != nil {
		return ""
	}
	get := func(path ...string) string {
		var current any = payload
		for _, key := range path {
			m, ok := current.(map[string]any)
			if !ok {
				return ""
			}
			current = m[key]
		}
		value, _ := current.(string)
		return value
	}
	switch provider {
	case "razorpay":
		return get("payload", "payment_link", "entity", "id")
	case "stripe":
		return get("data", "object", "id")
	case "paypal":
		return get("resource", "id")
	}
	return ""
}
