package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/integrations"
)

var courierProviders = map[string]bool{"shiprocket": true, "delhivery": true, "generic": true}

func (a *API) ensureCourierWebhookToken(ctx context.Context, tenantID string) (string, error) {
	var token string
	err := a.pool.QueryRow(ctx, `SELECT token FROM courier_webhook_tokens WHERE tenant_id=$1`, tenantID).Scan(&token)
	if err == nil {
		return token, nil
	}
	token = strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := a.pool.Exec(ctx, `
		INSERT INTO courier_webhook_tokens (tenant_id, token) VALUES ($1,$2)
		ON CONFLICT (tenant_id) DO NOTHING`, tenantID, token); err != nil {
		return "", err
	}
	_ = a.pool.QueryRow(ctx, `SELECT token FROM courier_webhook_tokens WHERE tenant_id=$1`, tenantID).Scan(&token)
	return token, nil
}

func (a *API) handleGetCourierWebhook(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	token, err := a.ensureCourierWebhookToken(r.Context(), p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{
		"token": token, "path": "/api/v1/webhooks/courier/" + token,
	}, nil)
}

func (a *API) handleRotateCourierWebhook(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	token := strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO courier_webhook_tokens (tenant_id, token) VALUES ($1,$2)
		ON CONFLICT (tenant_id) DO UPDATE SET token=EXCLUDED.token, created_at=now()`,
		p.ActiveTenant.ID, token); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{
		"token": token, "path": "/api/v1/webhooks/courier/" + token,
	}, nil)
}

func (a *API) loadCourierShipment(ctx context.Context, tenantID, deliveryID string) (integrations.CourierShipment, error) {
	var shipment integrations.CourierShipment
	err := a.pool.QueryRow(ctx, `
		SELECT o.order_number, o.received_date::text, c.name,
		       COALESCE(a.line1,''), COALESCE(a.city,''), COALESCE(a.state_code,''),
		       COALESCE(a.postal_code,''), COALESCE(c.phone,'')::text, o.grand_total::text
		FROM deliveries d
		JOIN sales_orders o ON o.tenant_id=d.tenant_id AND o.id=d.order_id
		JOIN customers c ON c.tenant_id=o.tenant_id AND c.id=o.customer_id
		LEFT JOIN LATERAL (
		  SELECT line1, city, state_code, postal_code FROM customer_addresses
		  WHERE tenant_id=o.tenant_id AND customer_id=o.customer_id
		  ORDER BY (address_type='shipping') DESC, is_default DESC, created_at DESC LIMIT 1
		) a ON true
		WHERE d.tenant_id=$1 AND d.id=$2`, tenantID, deliveryID).
		Scan(&shipment.OrderNumber, &shipment.OrderDate, &shipment.CustomerName,
			&shipment.Address, &shipment.City, &shipment.State, &shipment.Pincode,
			&shipment.Phone, &shipment.DeclaredValue)
	if err != nil {
		return shipment, err
	}
	rows, err := a.pool.Query(ctx, `
		SELECT description, COALESCE(unit,'pcs'), quantity, unit_rate::text
		FROM sales_order_lines WHERE tenant_id=$1 AND order_id=(SELECT order_id FROM deliveries WHERE tenant_id=$1 AND id=$2)
		ORDER BY sort_order`, tenantID, deliveryID)
	if err != nil {
		return shipment, err
	}
	defer rows.Close()
	for rows.Next() {
		var name, unit, price string
		var quantity float64
		if err := rows.Scan(&name, &unit, &quantity, &price); err != nil {
			continue
		}
		units := int(quantity)
		if units < 1 {
			units = 1
		}
		shipment.Items = append(shipment.Items, integrations.CourierItem{
			Name: name, SKU: "", Units: units, Price: price})
	}
	shipment.Weight = "0.5"
	return shipment, rows.Err()
}

func (a *API) handleBookCourierShipment(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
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
	_ = decodeJSON(w, r, &req)
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	tenantID := p.ActiveTenant.ID
	if provider == "" {
		_ = a.pool.QueryRow(r.Context(), `
			SELECT provider FROM tenant_integrations
			WHERE tenant_id=$1 AND category='logistics' AND enabled ORDER BY provider LIMIT 1`, tenantID).Scan(&provider)
	}
	if !courierProviders[provider] {
		a.fail(w, r, invalid("provider", "COURIER_NOT_CONFIGURED", "Connect a courier provider before booking."))
		return
	}
	config, enabled, err := a.integrationConfig(r.Context(), tenantID, "logistics", provider)
	if err != nil || !enabled {
		a.fail(w, r, invalid("provider", "COURIER_NOT_CONFIGURED", "Enable this courier integration first."))
		return
	}
	shipment, err := a.loadCourierShipment(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	booking, err := integrations.BookShipment(r.Context(), provider, config, shipment)
	if err != nil {
		a.markIntegrationCheck(r.Context(), tenantID, "logistics", provider, "booking error: "+err.Error())
		a.fail(w, r, err)
		return
	}
	status := normalizeCourierStatus(booking.Status)
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE deliveries
			SET carrier=$3, tracking_number=$4, courier_provider=$5,
			    status=CASE WHEN status='planned' THEN 'dispatched' ELSE status END,
			    dispatched_at=COALESCE(dispatched_at, now())
			WHERE tenant_id=$1 AND id=$2`,
			tenantID, id, booking.Carrier, booking.TrackingNumber, provider); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO delivery_events (tenant_id, delivery_id, status, note, occurred_at, created_by)
			VALUES ($1,$2,'in_transit',$3,now(),$4)`,
			tenantID, id, "Booked with "+booking.Carrier+" · "+booking.TrackingNumber, p.User.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'delivery.courier_booked','delivery',$2,$3)`,
			tenantID, id, map[string]any{"provider": provider, "tracking_number": booking.TrackingNumber,
				"carrier": booking.Carrier}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "delivery.courier_booked", EntityType: "delivery", EntityID: &id,
			After: map[string]any{"provider": provider, "tracking_number": booking.TrackingNumber,
				"carrier": booking.Carrier, "status": status},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.markIntegrationCheck(r.Context(), tenantID, "logistics", provider, "booked "+booking.TrackingNumber)
	writeData(w, http.StatusCreated, map[string]any{"provider": provider, "booking": booking}, nil)
}

func (a *API) handleTrackCourierShipment(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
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
	_ = decodeJSON(w, r, &req)
	tenantID := p.ActiveTenant.ID
	var provider, trackingNumber string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT COALESCE(courier_provider,''), COALESCE(tracking_number,'')
		FROM deliveries WHERE tenant_id=$1 AND id=$2`, tenantID, id).
		Scan(&provider, &trackingNumber); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if req.Provider != "" {
		provider = strings.ToLower(strings.TrimSpace(req.Provider))
	}
	if provider == "" || trackingNumber == "" {
		a.fail(w, r, invalid("provider", "NOT_BOOKED", "Book the shipment before pulling tracking."))
		return
	}
	config, enabled, err := a.integrationConfig(r.Context(), tenantID, "logistics", provider)
	if err != nil || !enabled {
		a.fail(w, r, invalid("provider", "COURIER_NOT_CONFIGURED", "This courier integration is not enabled."))
		return
	}
	events, err := integrations.TrackShipment(r.Context(), provider, config, trackingNumber)
	if err != nil {
		a.markIntegrationCheck(r.Context(), tenantID, "logistics", provider, "tracking error: "+err.Error())
		a.fail(w, r, err)
		return
	}
	added := a.insertCourierTrackingEvents(r.Context(), tenantID, id, events, p.User.ID)
	a.markIntegrationCheck(r.Context(), tenantID, "logistics", provider, fmt.Sprintf("tracked %d events", added))
	all, _ := a.loadDeliveryEvents(r, tenantID, id)
	writeData(w, http.StatusOK, map[string]any{"provider": provider, "tracking_number": trackingNumber,
		"added": added, "events": all}, nil)
}

func (a *API) insertCourierTrackingEvents(ctx context.Context, tenantID, deliveryID string,
	events []integrations.CourierTrackingEvent, userID string) int {
	added := 0
	for _, event := range events {
		status := normalizeCourierStatus(event.Status)
		tag, err := a.pool.Exec(ctx, `
			INSERT INTO delivery_events (tenant_id, delivery_id, status, location, note, occurred_at, created_by)
			SELECT $1,$2,$3::varchar,NULLIF($4,''),NULLIF($5,''),$6,NULLIF($7,'')::uuid
			WHERE NOT EXISTS (
			  SELECT 1 FROM delivery_events WHERE tenant_id=$1 AND delivery_id=$2 AND status=$3::varchar
			    AND COALESCE(location,'')=COALESCE($4,'') AND occurred_at=$6
			)`, tenantID, deliveryID, status, event.Location, event.Note, event.OccurredAt, userID)
		if err != nil || tag.RowsAffected() == 0 {
			continue
		}
		added++
		if status == "delivered" {
			_, _ = a.pool.Exec(ctx, `
				UPDATE deliveries SET status='delivered', delivered_at=COALESCE(delivered_at, now())
				WHERE tenant_id=$1 AND id=$2`, tenantID, deliveryID)
		} else if status == "out_for_delivery" {
			_, _ = a.pool.Exec(ctx, `
				UPDATE deliveries SET status=CASE WHEN status='planned' THEN 'dispatched' ELSE status END
				WHERE tenant_id=$1 AND id=$2`, tenantID, deliveryID)
		}
	}
	return added
}

type courierWebhookPayload struct {
	EventID        string          `json:"event_id"`
	Provider       string          `json:"provider"`
	TrackingNumber string          `json:"tracking_number"`
	AWB            string          `json:"awb"`
	OrderNumber    string          `json:"order_number"`
	Status         string          `json:"status"`
	Location       string          `json:"location"`
	Note           string          `json:"note"`
	OccurredAt     string          `json:"occurred_at"`
	Raw            json.RawMessage `json:"raw"`
}

func (a *API) handleCourierWebhook(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	if token == "" {
		writeError(w, r, http.StatusNotFound, "COURIER_WEBHOOK_NOT_FOUND", "Unknown courier webhook token.")
		return
	}
	var tenantID string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT tenant_id FROM courier_webhook_tokens WHERE token=$1`, token).Scan(&tenantID); err != nil {
		writeError(w, r, http.StatusNotFound, "COURIER_WEBHOOK_NOT_FOUND", "Unknown courier webhook token.")
		return
	}
	var payload courierWebhookPayload
	if err := decodeJSON(w, r, &payload); err != nil {
		a.fail(w, r, err)
		return
	}
	tracking := strings.TrimSpace(payload.TrackingNumber)
	if tracking == "" {
		tracking = strings.TrimSpace(payload.AWB)
	}
	if tracking == "" && strings.TrimSpace(payload.OrderNumber) == "" {
		a.fail(w, r, invalid("tracking_number", "REQUIRED", "Provide a tracking number or order number."))
		return
	}
	provider := strings.ToLower(strings.TrimSpace(payload.Provider))
	if provider == "" {
		provider = "courier"
	}
	status := normalizeCourierStatus(payload.Status)
	occurred := time.Now()
	if strings.TrimSpace(payload.OccurredAt) != "" {
		if parsed, err := time.Parse(time.RFC3339, payload.OccurredAt); err == nil {
			occurred = parsed
		}
	}
	eventID := strings.TrimSpace(payload.EventID)
	if eventID == "" {
		sum := sha256.Sum256([]byte(provider + "|" + tracking + "|" + payload.OrderNumber + "|" +
			payload.Status + "|" + occurred.Format(time.RFC3339)))
		eventID = hex.EncodeToString(sum[:16])
	}
	raw := payload.Raw
	if len(raw) == 0 {
		raw, _ = json.Marshal(payload)
	}
	var deliveryID string
	err := a.pool.QueryRow(r.Context(), `
		SELECT d.id FROM deliveries d
		WHERE d.tenant_id=$1 AND (
		  ($2 <> '' AND upper(d.tracking_number)=upper($2))
		  OR ($2 = '' AND d.order_id=(SELECT id FROM sales_orders WHERE tenant_id=$1 AND upper(order_number)=upper($3)))
		)
		ORDER BY d.created_at DESC LIMIT 1`, tenantID, tracking, payload.OrderNumber).Scan(&deliveryID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "SHIPMENT_NOT_FOUND", "No delivery matches this tracking number.")
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		INSERT INTO courier_webhook_events (tenant_id, provider, event_id, delivery_id, status, payload)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (tenant_id, provider, event_id) DO NOTHING`,
		tenantID, provider, eventID, deliveryID, status, raw)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeData(w, http.StatusOK, map[string]any{"status": "duplicate", "event_id": eventID}, nil)
		return
	}
	added := a.insertCourierTrackingEvents(r.Context(), tenantID, deliveryID,
		[]integrations.CourierTrackingEvent{{Status: status, Location: payload.Location,
			Note: payload.Note, OccurredAt: occurred}}, "")
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, Action: "delivery.courier_webhook", EntityType: "delivery", EntityID: &deliveryID,
		After: map[string]any{"provider": provider, "event_id": eventID, "status": status, "added": added},
	})
	writeData(w, http.StatusAccepted, map[string]any{"status": "accepted", "event_id": eventID,
		"delivery_id": deliveryID, "tracking_status": status, "events_added": added}, nil)
}

func normalizeCourierStatus(raw string) string { return integrations.NormalizeCourierStatus(raw) }
