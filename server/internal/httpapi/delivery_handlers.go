package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

type deliveryLine struct {
	ID          string `json:"id"`
	OrderLineID string `json:"order_line_id"`
	Description string `json:"description"`
	Quantity    string `json:"quantity"`
}

type delivery struct {
	ID             string         `json:"id"`
	DeliveryNumber string         `json:"delivery_number"`
	OrderID        string         `json:"order_id"`
	OrderNumber    string         `json:"order_number"`
	CustomerName   string         `json:"customer_name"`
	DeliveryDate   string         `json:"delivery_date"`
	Status         string         `json:"status"`
	Carrier        *string        `json:"carrier,omitempty"`
	TrackingNumber *string        `json:"tracking_number,omitempty"`
	Notes          *string        `json:"notes,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	Lines          []deliveryLine `json:"lines,omitempty"`
}

const deliverySelect = `
	SELECT d.id, d.delivery_number, d.order_id, o.order_number, c.name,
	       d.delivery_date::text, d.status, d.carrier, d.tracking_number, d.notes, d.created_at
	FROM deliveries d
	JOIN sales_orders o ON o.tenant_id = d.tenant_id AND o.id = d.order_id
	JOIN customers c ON c.tenant_id = o.tenant_id AND c.id = o.customer_id`

func scanDelivery(row rowScanner) (delivery, error) {
	var d delivery
	err := row.Scan(&d.ID, &d.DeliveryNumber, &d.OrderID, &d.OrderNumber, &d.CustomerName,
		&d.DeliveryDate, &d.Status, &d.Carrier, &d.TrackingNumber, &d.Notes, &d.CreatedAt)
	return d, err
}

func (a *API) loadDelivery(ctx context.Context, tenantID, id string) (delivery, error) {
	d, err := scanDelivery(a.pool.QueryRow(ctx, deliverySelect+`
		WHERE d.tenant_id = $1 AND d.id = $2`, tenantID, id))
	if err != nil {
		return delivery{}, err
	}
	rows, err := a.pool.Query(ctx, `
		SELECT dl.id, dl.order_line_id, ol.description, dl.quantity::text
		FROM delivery_lines dl
		JOIN sales_order_lines ol ON ol.tenant_id = dl.tenant_id AND ol.id = dl.order_line_id
		WHERE dl.tenant_id = $1 AND dl.delivery_id = $2
		ORDER BY ol.sort_order`, tenantID, id)
	if err != nil {
		return delivery{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var l deliveryLine
		if err := rows.Scan(&l.ID, &l.OrderLineID, &l.Description, &l.Quantity); err != nil {
			return delivery{}, err
		}
		d.Lines = append(d.Lines, l)
	}
	return d, rows.Err()
}

type deliveryLineInput struct {
	OrderLineID string `json:"order_line_id"`
	Quantity    string `json:"quantity"`
}

type deliveryCreateRequest struct {
	OrderID        string              `json:"order_id"`
	DeliveryDate   string              `json:"delivery_date"`
	Carrier        string              `json:"carrier"`
	TrackingNumber string              `json:"tracking_number"`
	Notes          string              `json:"notes"`
	Lines          []deliveryLineInput `json:"lines"`
}

func (a *API) handleCreateDelivery(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.create") {
		return
	}
	var req deliveryCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.OrderID); err != nil {
		a.fail(w, r, invalid("order_id", "INVALID", "Select a valid order."))
		return
	}
	date, err := parseDate(req.DeliveryDate, "delivery_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Lines) == 0 || len(req.Lines) > 50 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "A delivery needs between 1 and 50 lines."))
		return
	}
	if len(req.Carrier) > 160 || len(req.TrackingNumber) > 160 {
		a.fail(w, r, invalid("carrier", "TOO_LONG", "Carrier and tracking number must be 160 characters or fewer."))
		return
	}

	tenantID := p.ActiveTenant.ID
	var orderStatus string
	var orderReceived time.Time
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status, received_date FROM sales_orders WHERE tenant_id = $1 AND id = $2`,
		tenantID, req.OrderID).Scan(&orderStatus, &orderReceived); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, invalid("order_id", "NOT_FOUND", "Order was not found."))
			return
		}
		a.fail(w, r, err)
		return
	}
	if orderStatus == "cancelled" || orderStatus == "closed" {
		a.fail(w, r, invalid("order_id", "INVALID_STATE", "Deliveries cannot be added to a cancelled or closed order."))
		return
	}
	if date.Before(orderReceived) {
		a.fail(w, r, invalid("delivery_date", "DATE_ORDER", "Delivery date must not precede the order received date."))
		return
	}

	requested := map[string]decimal.Decimal{}
	for _, in := range req.Lines {
		if _, err := uuid.Parse(in.OrderLineID); err != nil {
			a.fail(w, r, invalid("lines", "INVALID", "Each line needs a valid order line id."))
			return
		}
		qty, err := parseDecimal(in.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		requested[in.OrderLineID] = requested[in.OrderLineID].Add(qty)
	}

	var deliveryID, deliveryNumber string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		for lineID, want := range requested {
			var description string
			var ordered decimal.Decimal
			if err := tx.QueryRow(r.Context(), `
				SELECT description, quantity FROM sales_order_lines
				WHERE tenant_id = $1 AND order_id = $2 AND id = $3`,
				tenantID, req.OrderID, lineID).Scan(&description, &ordered); err != nil {
				return invalid("lines", "NOT_FOUND", "An order line was not found on this order.")
			}
			var already decimal.Decimal
			if err := tx.QueryRow(r.Context(), `
				SELECT COALESCE(sum(dl.quantity),0)
				FROM delivery_lines dl
				JOIN deliveries d ON d.tenant_id = dl.tenant_id AND d.id = dl.delivery_id
				WHERE dl.tenant_id = $1 AND dl.order_line_id = $2 AND d.status <> 'cancelled'`,
				tenantID, lineID).Scan(&already); err != nil {
				return err
			}
			if already.Add(want).GreaterThan(ordered) {
				return invalid("lines", "OVER_DELIVERY", "Delivery quantity exceeds the remaining ordered quantity for "+description+".")
			}
		}

		number, err := numbering.Next(r.Context(), tx, tenantID, "delivery", "DEL-", 5)
		if err != nil {
			return err
		}
		deliveryNumber = number
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO deliveries
				(tenant_id, delivery_number, order_id, delivery_date, status, carrier, tracking_number, notes, created_by)
			VALUES ($1,$2,$3,$4,'planned',$5,$6,$7,$8)
			RETURNING id`, tenantID, number, req.OrderID, date,
			nullIfEmpty(req.Carrier), nullIfEmpty(req.TrackingNumber), nullIfEmpty(req.Notes), p.User.ID,
		).Scan(&deliveryID); err != nil {
			return err
		}
		for lineID, qty := range requested {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO delivery_lines (tenant_id, delivery_id, order_line_id, quantity)
				VALUES ($1,$2,$3,$4)`, tenantID, deliveryID, lineID, qty.String()); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, 'dispatch.created', 'delivery', $2, $3)`,
			tenantID, deliveryID, map[string]any{
				"delivery_id": deliveryID, "delivery_number": deliveryNumber,
				"order_id": req.OrderID, "delivery_date": date.Format("2006-01-02"),
			}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "delivery.created", EntityType: "delivery", EntityID: &deliveryID,
			After:         map[string]any{"delivery_number": deliveryNumber, "order_id": req.OrderID},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	d, err := a.loadDelivery(r.Context(), tenantID, deliveryID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, d, nil)
}

func (a *API) handleListDeliveries(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.view") {
		return
	}
	orderID := strings.TrimSpace(r.URL.Query().Get("order_id"))
	rows, err := a.pool.Query(r.Context(), deliverySelect+`
		WHERE d.tenant_id = $1
		  AND (NULLIF($2,'')::uuid IS NULL OR d.order_id = NULLIF($2,'')::uuid)
		ORDER BY d.delivery_date DESC, d.created_at DESC
		LIMIT 100`, p.ActiveTenant.ID, orderID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []delivery{}
	for rows.Next() {
		d, err := scanDelivery(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, d)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleGetDelivery(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	d, err := a.loadDelivery(r.Context(), p.ActiveTenant.ID, id)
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

func (a *API) handleDispatchDelivery(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.updateDeliveryStatus(w, r, p, "dispatched", []string{"planned"})
}

func (a *API) handleDeliverDelivery(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID

	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status, orderID string
		if err := tx.QueryRow(r.Context(), `
			SELECT status, order_id FROM deliveries
			WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, tenantID, id).Scan(&status, &orderID); err != nil {
			return err
		}
		if status == "delivered" {
			return invalid("status", "INVALID_TRANSITION", "This delivery is already delivered.")
		}
		if status == "cancelled" {
			return invalid("status", "INVALID_TRANSITION", "A cancelled delivery cannot be delivered.")
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE deliveries SET status = 'delivered' WHERE tenant_id = $1 AND id = $2`, tenantID, id); err != nil {
			return err
		}

		var ordered, delivered decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(sum(quantity),0) FROM sales_order_lines
			WHERE tenant_id = $1 AND order_id = $2`, tenantID, orderID).Scan(&ordered); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(sum(dl.quantity),0)
			FROM delivery_lines dl
			JOIN deliveries d ON d.tenant_id = dl.tenant_id AND d.id = dl.delivery_id
			WHERE dl.tenant_id = $1 AND d.order_id = $2 AND d.status = 'delivered'`,
			tenantID, orderID).Scan(&delivered); err != nil {
			return err
		}
		newStatus := "partially_delivered"
		if delivered.GreaterThanOrEqual(ordered) {
			newStatus = "delivered"
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE sales_orders SET status = $3, version = version + 1 WHERE tenant_id = $1 AND id = $2`,
			tenantID, orderID, newStatus); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, 'delivery.confirmed', 'delivery', $2, $3)`,
			tenantID, id, map[string]any{"delivery_id": id, "order_id": orderID, "order_status": newStatus}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "delivery.confirmed", EntityType: "delivery", EntityID: &id,
			Before:        map[string]any{"status": status},
			After:         map[string]any{"status": "delivered", "order_status": newStatus},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	d, err := a.loadDelivery(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, d, nil)
}

func (a *API) updateDeliveryStatus(w http.ResponseWriter, r *http.Request, p identity.Principal, next string, from []string) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var current string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status FROM deliveries WHERE tenant_id = $1 AND id = $2`, tenantID, id).Scan(&current); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, errNotFound)
			return
		}
		a.fail(w, r, err)
		return
	}
	allowed := false
	for _, s := range from {
		if current == s {
			allowed = true
		}
	}
	if !allowed {
		a.fail(w, r, invalid("status", "INVALID_TRANSITION", "This delivery cannot move to "+next+" from "+current+"."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE deliveries SET status = $3 WHERE tenant_id = $1 AND id = $2`, tenantID, id, next); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "delivery." + next, EntityType: "delivery", EntityID: &id,
			Before: map[string]any{"status": current}, After: map[string]any{"status": next},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	d, err := a.loadDelivery(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, d, nil)
}
