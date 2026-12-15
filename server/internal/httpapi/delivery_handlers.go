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
	ID          string  `json:"id"`
	OrderLineID string  `json:"order_line_id"`
	VariantID   *string `json:"variant_id,omitempty"`
	VariantCode *string `json:"variant_code,omitempty"`
	Size        *string `json:"size,omitempty"`
	Color       *string `json:"color,omitempty"`
	Description string  `json:"description"`
	Quantity    string  `json:"quantity"`
}

func deliveryLineDisplay(l deliveryLine) string {
	text := l.Description
	for _, attr := range []*string{l.VariantCode, l.Size, l.Color} {
		if attr == nil {
			continue
		}
		value := strings.TrimSpace(*attr)
		if value != "" && !strings.Contains(text, value) {
			text += " · " + value
		}
	}
	return text
}

type delivery struct {
	ID                string         `json:"id"`
	DeliveryNumber    string         `json:"delivery_number"`
	OrderID           string         `json:"order_id"`
	OrderNumber       string         `json:"order_number"`
	CustomerName      string         `json:"customer_name"`
	DeliveryDate      string         `json:"delivery_date"`
	Status            string         `json:"status"`
	Carrier           *string        `json:"carrier,omitempty"`
	TrackingNumber    *string        `json:"tracking_number,omitempty"`
	TransporterName   *string        `json:"transporter_name,omitempty"`
	TransporterGSTIN  *string        `json:"transporter_gstin,omitempty"`
	TransporterID     *string        `json:"transporter_id,omitempty"`
	TransporterPhone  *string        `json:"transporter_phone,omitempty"`
	VehicleNumber     *string        `json:"vehicle_number,omitempty"`
	TransportMode     string         `json:"transport_mode"`
	TransportDistance *int           `json:"transport_distance_km,omitempty"`
	EWayBillNumber    *string        `json:"eway_bill_number,omitempty"`
	EWayBillDate      *string        `json:"eway_bill_date,omitempty"`
	EWayValidUntil    *time.Time     `json:"eway_valid_until,omitempty"`
	EWayStatus        string         `json:"eway_status"`
	Notes             *string        `json:"notes,omitempty"`
	CreatedAt         time.Time      `json:"created_at"`
	Lines             []deliveryLine `json:"lines,omitempty"`
}

const deliverySelect = `
	SELECT d.id, d.delivery_number, d.order_id, o.order_number, c.name,
	       d.delivery_date::text, d.status, d.carrier, d.tracking_number,
	       d.transporter_name, d.transporter_gstin, d.transporter_id, d.transporter_phone,
	       d.vehicle_number, d.transport_mode, d.transport_distance_km,
	       d.eway_bill_number, d.eway_bill_date::text, d.eway_valid_until, d.eway_status,
	       d.notes, d.created_at
	FROM deliveries d
	JOIN sales_orders o ON o.tenant_id = d.tenant_id AND o.id = d.order_id
	JOIN customers c ON c.tenant_id = o.tenant_id AND c.id = o.customer_id`

func scanDelivery(row rowScanner) (delivery, error) {
	var d delivery
	err := row.Scan(&d.ID, &d.DeliveryNumber, &d.OrderID, &d.OrderNumber, &d.CustomerName,
		&d.DeliveryDate, &d.Status, &d.Carrier, &d.TrackingNumber,
		&d.TransporterName, &d.TransporterGSTIN, &d.TransporterID, &d.TransporterPhone,
		&d.VehicleNumber, &d.TransportMode, &d.TransportDistance,
		&d.EWayBillNumber, &d.EWayBillDate, &d.EWayValidUntil, &d.EWayStatus,
		&d.Notes, &d.CreatedAt)
	return d, err
}

func (a *API) loadDelivery(ctx context.Context, tenantID, id string) (delivery, error) {
	d, err := scanDelivery(a.pool.QueryRow(ctx, deliverySelect+`
		WHERE d.tenant_id = $1 AND d.id = $2`, tenantID, id))
	if err != nil {
		return delivery{}, err
	}
	rows, err := a.pool.Query(ctx, `
		SELECT dl.id, dl.order_line_id, ol.variant_id::text, ol.variant_code, ol.size, ol.color,
		       ol.description, dl.quantity::text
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
		if err := rows.Scan(&l.ID, &l.OrderLineID, &l.VariantID, &l.VariantCode, &l.Size, &l.Color,
			&l.Description, &l.Quantity); err != nil {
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
	OrderID           string              `json:"order_id"`
	DeliveryDate      string              `json:"delivery_date"`
	Carrier           string              `json:"carrier"`
	TrackingNumber    string              `json:"tracking_number"`
	TransporterName   string              `json:"transporter_name"`
	TransporterGSTIN  string              `json:"transporter_gstin"`
	TransporterID     string              `json:"transporter_id"`
	TransporterPhone  string              `json:"transporter_phone"`
	VehicleNumber     string              `json:"vehicle_number"`
	TransportMode     string              `json:"transport_mode"`
	TransportDistance string              `json:"transport_distance_km"`
	EWayBillNumber    string              `json:"eway_bill_number"`
	EWayBillDate      string              `json:"eway_bill_date"`
	EWayStatus        string              `json:"eway_status"`
	Notes             string              `json:"notes"`
	Lines             []deliveryLineInput `json:"lines"`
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

	if len(req.TransporterName) > 160 || len(req.VehicleNumber) > 40 || len(req.TransporterPhone) > 32 {
		a.fail(w, r, invalid("transporter_name", "TOO_LONG", "Transporter details are too long."))
		return
	}
	if req.TransporterGSTIN != "" && !gstinPattern.MatchString(strings.ToUpper(strings.TrimSpace(req.TransporterGSTIN))) {
		a.fail(w, r, invalid("transporter_gstin", "INVALID", "Transporter GSTIN is invalid."))
		return
	}
	transportMode, distance, ewayStatus, ewayDate, err := normalizeTransport(req.TransportMode,
		req.TransportDistance, req.EWayStatus, req.EWayBillNumber, req.EWayBillDate)
	if err != nil {
		a.fail(w, r, err)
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
				(tenant_id, delivery_number, order_id, delivery_date, status, carrier, tracking_number,
				 transporter_name, transporter_gstin, transporter_id, transporter_phone, vehicle_number,
				 transport_mode, transport_distance_km, eway_bill_number, eway_bill_date,
				 eway_status, notes, created_by)
			VALUES ($1,$2,$3,$4,'planned',$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
			RETURNING id`, tenantID, number, req.OrderID, date,
			nullIfEmpty(req.Carrier), nullIfEmpty(req.TrackingNumber),
			nullIfEmpty(req.TransporterName), nullIfEmpty(strings.ToUpper(req.TransporterGSTIN)),
			nullIfEmpty(req.TransporterID), nullIfEmpty(req.TransporterPhone), nullIfEmpty(req.VehicleNumber),
			transportMode, distance, nullIfEmpty(req.EWayBillNumber), ewayDate, ewayStatus,
			nullIfEmpty(req.Notes), p.User.ID,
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
			UPDATE deliveries SET status='delivered', delivered_at=COALESCE(delivered_at, now()),
			       dispatched_at=COALESCE(dispatched_at, now())
			WHERE tenant_id = $1 AND id = $2`, tenantID, id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO delivery_events (tenant_id, delivery_id, status, note, created_by)
			VALUES ($1,$2,'delivered','Delivery marked delivered',$3)`, tenantID, id, p.User.ID); err != nil {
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
			UPDATE deliveries SET status = $3::text,
			       dispatched_at = CASE WHEN $3::text='dispatched' THEN COALESCE(dispatched_at, now()) ELSE dispatched_at END
			WHERE tenant_id = $1 AND id = $2`, tenantID, id, next); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO delivery_events (tenant_id, delivery_id, status, note, created_by)
			VALUES ($1,$2,$3,$4,$5)`, tenantID, id,
			"in_transit", "Delivery marked dispatched", p.User.ID); err != nil {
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

func normalizeTransport(mode, distanceRaw, ewayStatus, ewayNumber, ewayDate string) (string, any, string, any, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "road"
	}
	switch mode {
	case "road", "rail", "air", "ship", "pipeline", "other":
	default:
		return "", nil, "", nil, invalid("transport_mode", "INVALID", "Transport mode must be road, rail, air, ship, pipeline or other.")
	}
	var distance any
	if strings.TrimSpace(distanceRaw) != "" {
		parsed, err := parseDecimal(distanceRaw, "transport_distance_km", decimal.Zero, decimal.NewFromInt(100000), true)
		if err != nil {
			return "", nil, "", nil, err
		}
		distance = parsed.IntPart()
	}
	ewayStatus = strings.ToLower(strings.TrimSpace(ewayStatus))
	if ewayStatus == "" {
		if strings.TrimSpace(ewayNumber) != "" {
			ewayStatus = "generated"
		} else {
			ewayStatus = "not_required"
		}
	}
	switch ewayStatus {
	case "not_required", "pending", "generated", "cancelled":
	default:
		return "", nil, "", nil, invalid("eway_status", "INVALID", "E-way status must be not_required, pending, generated or cancelled.")
	}
	if ewayStatus == "generated" && strings.TrimSpace(ewayNumber) == "" {
		return "", nil, "", nil, invalid("eway_bill_number", "REQUIRED", "Enter the e-way bill number when status is generated.")
	}
	var ewayDateAny any
	if strings.TrimSpace(ewayDate) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(ewayDate))
		if err != nil {
			return "", nil, "", nil, invalid("eway_bill_date", "INVALID", "E-way bill date must be YYYY-MM-DD.")
		}
		ewayDateAny = parsed.Format("2006-01-02")
	}
	return mode, distance, ewayStatus, ewayDateAny, nil
}

func (a *API) handleUpdateDeliveryTransport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Carrier           string `json:"carrier"`
		TransporterName   string `json:"transporter_name"`
		TransporterGSTIN  string `json:"transporter_gstin"`
		TransporterID     string `json:"transporter_id"`
		TransporterPhone  string `json:"transporter_phone"`
		VehicleNumber     string `json:"vehicle_number"`
		TransportMode     string `json:"transport_mode"`
		TransportDistance string `json:"transport_distance_km"`
		EWayBillNumber    string `json:"eway_bill_number"`
		EWayBillDate      string `json:"eway_bill_date"`
		EWayStatus        string `json:"eway_status"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Carrier) > 160 || len(req.TransporterName) > 160 || len(req.VehicleNumber) > 40 ||
		len(req.TransporterPhone) > 32 {
		a.fail(w, r, invalid("transport", "TOO_LONG", "Transport details are too long."))
		return
	}
	if req.TransporterGSTIN != "" && !gstinPattern.MatchString(strings.ToUpper(strings.TrimSpace(req.TransporterGSTIN))) {
		a.fail(w, r, invalid("transporter_gstin", "INVALID", "Transporter GSTIN is invalid."))
		return
	}
	mode, distance, ewayStatus, ewayDate, err := normalizeTransport(req.TransportMode,
		req.TransportDistance, req.EWayStatus, req.EWayBillNumber, req.EWayBillDate)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var ewayValid any
	if ewayStatus == "generated" {
		ewayValid = time.Now().Add(24 * time.Hour)
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE deliveries SET carrier=NULLIF($3,''), transporter_name=NULLIF($4,''),
		  transporter_gstin=NULLIF($5,''), transporter_id=NULLIF($6,''), transporter_phone=NULLIF($7,''),
		  vehicle_number=NULLIF($8,''), transport_mode=$9, transport_distance_km=$10,
		  eway_bill_number=NULLIF($11,''), eway_bill_date=$12, eway_status=$13::varchar,
		  eway_valid_until=CASE WHEN $13::text='generated' THEN COALESCE($14, now()+interval '24 hours') ELSE NULL END,
		  updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, tenantID, id, strings.TrimSpace(req.Carrier),
		strings.TrimSpace(req.TransporterName), strings.ToUpper(strings.TrimSpace(req.TransporterGSTIN)),
		strings.TrimSpace(req.TransporterID), strings.TrimSpace(req.TransporterPhone),
		strings.TrimSpace(req.VehicleNumber), mode, distance, strings.TrimSpace(req.EWayBillNumber),
		ewayDate, ewayStatus, ewayValid)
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
		Action: "delivery.transport_updated", EntityType: "delivery", EntityID: &id,
		After: map[string]any{"transporter_name": req.TransporterName, "vehicle_number": req.VehicleNumber,
			"eway_bill_number": req.EWayBillNumber, "eway_status": ewayStatus},
		CorrelationID: correlationID(r.Context()),
	})
	d, err := a.loadDelivery(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, d, nil)
}
