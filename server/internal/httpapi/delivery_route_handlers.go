package httpapi

import (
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

func (a *API) handleListVehicles(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name, vehicle_type, COALESCE(registration,''), capacity_kg::text,
		       capacity_volume::text, COALESCE(driver_name,''), COALESCE(driver_phone,''), active,
		       COALESCE(notes,'')
		FROM vehicles WHERE tenant_id=$1 ORDER BY active DESC, name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name, kind, registration, capacity, volume, driver, phone, notes string
		var active bool
		if err := rows.Scan(&id, &code, &name, &kind, &registration, &capacity, &volume,
			&driver, &phone, &active, &notes); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "code": code, "name": name, "vehicle_type": kind,
			"registration": registration, "capacity_kg": capacity, "capacity_volume": volume,
			"driver_name": driver, "driver_phone": phone, "active": active, "notes": notes})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateVehicle(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
		return
	}
	var req struct {
		Code         string `json:"code"`
		Name         string `json:"name"`
		VehicleType  string `json:"vehicle_type"`
		Registration string `json:"registration"`
		CapacityKG   string `json:"capacity_kg"`
		DriverName   string `json:"driver_name"`
		DriverPhone  string `json:"driver_phone"`
		Notes        string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Code == "" || len(req.Code) > 40 || len(req.Name) < 2 || len(req.Name) > 160 {
		a.fail(w, r, invalid("code", "INVALID", "Vehicle code and name are required."))
		return
	}
	capacity := decimal.Zero
	if strings.TrimSpace(req.CapacityKG) != "" {
		parsed, err := parseDecimal(req.CapacityKG, "capacity_kg", decimal.Zero, decimal.NewFromInt(1_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		capacity = parsed
	}
	if req.VehicleType == "" {
		req.VehicleType = "truck"
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO vehicles (tenant_id, code, name, vehicle_type, registration, capacity_kg,
		  driver_name, driver_phone, notes)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),$6,NULLIF($7,''),NULLIF($8,''),NULLIF($9,'')) RETURNING id`,
		p.ActiveTenant.ID, req.Code, req.Name, req.VehicleType, strings.TrimSpace(req.Registration),
		capacity.StringFixed(4), strings.TrimSpace(req.DriverName), strings.TrimSpace(req.DriverPhone),
		nullIfEmpty(req.Notes)).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleUpdateVehicle(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Name     *string `json:"name"`
		Active   *bool   `json:"active"`
		Driver   *string `json:"driver_name"`
		Capacity *string `json:"capacity_kg"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var capacity any
	if req.Capacity != nil {
		parsed, err := parseDecimal(*req.Capacity, "capacity_kg", decimal.Zero, decimal.NewFromInt(1_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		capacity = parsed.StringFixed(4)
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE vehicles SET name=COALESCE($3,name), active=COALESCE($4,active),
		    driver_name=COALESCE($5,driver_name), capacity_kg=COALESCE($6::numeric,capacity_kg),
		    updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, req.Name, req.Active, req.Driver, capacity)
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

func (a *API) handleListDeliveryRuns(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.view") {
		return
	}
	date := strings.TrimSpace(r.URL.Query().Get("date"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT r.id, r.run_number, r.run_date::text, COALESCE(r.vehicle_id::text,''), COALESCE(v.name,''),
		       r.driver_name, r.status, r.total_weight::text, COALESCE(r.notes,''),
		       (SELECT count(*) FROM delivery_run_stops s WHERE s.tenant_id=r.tenant_id AND s.run_id=r.id)
		FROM delivery_runs r
		LEFT JOIN vehicles v ON v.tenant_id=r.tenant_id AND v.id=r.vehicle_id
		WHERE r.tenant_id=$1 AND (NULLIF($2,'')::date IS NULL OR r.run_date=NULLIF($2,'')::date)
		ORDER BY r.run_date DESC, r.created_at DESC LIMIT 100`, p.ActiveTenant.ID, date)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, number, runDate, vehicleID, vehicleName, driver, status, weight, notes string
		var stops int
		if err := rows.Scan(&id, &number, &runDate, &vehicleID, &vehicleName, &driver, &status,
			&weight, &notes, &stops); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "run_number": number, "run_date": runDate,
			"vehicle_id": vehicleID, "vehicle_name": vehicleName, "driver_name": driver,
			"status": status, "total_weight": weight, "notes": notes, "stops": stops})
	}
	writeData(w, http.StatusOK, out, nil)
}

type routeStopInput struct {
	DeliveryID string `json:"delivery_id"`
	ETA        string `json:"eta"`
	Notes      string `json:"notes"`
}

func (a *API) handleCreateDeliveryRun(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
		return
	}
	var req struct {
		RunDate    string           `json:"run_date"`
		VehicleID  string           `json:"vehicle_id"`
		DriverName string           `json:"driver_name"`
		Notes      string           `json:"notes"`
		Stops      []routeStopInput `json:"stops"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	date, err := parseDate(req.RunDate, "run_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Stops) == 0 || len(req.Stops) > 100 {
		a.fail(w, r, invalid("stops", "OUT_OF_RANGE", "A route needs between 1 and 100 stops."))
		return
	}
	tenantID := p.ActiveTenant.ID
	seen := map[string]bool{}
	for _, stop := range req.Stops {
		if _, err := uuid.Parse(stop.DeliveryID); err != nil {
			a.fail(w, r, invalid("stops", "INVALID", "Each stop needs a valid delivery id."))
			return
		}
		if seen[stop.DeliveryID] {
			a.fail(w, r, invalid("stops", "DUPLICATE", "A delivery can only appear once in a route."))
			return
		}
		seen[stop.DeliveryID] = true
	}
	var capacity decimal.Decimal
	if req.VehicleID != "" {
		if _, err := uuid.Parse(req.VehicleID); err != nil {
			a.fail(w, r, invalid("vehicle_id", "INVALID", "Select a valid vehicle."))
			return
		}
		var active bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT capacity_kg, active FROM vehicles WHERE tenant_id=$1 AND id=$2`,
			tenantID, req.VehicleID).Scan(&capacity, &active); err != nil {
			a.fail(w, r, invalid("vehicle_id", "NOT_FOUND", "Vehicle was not found."))
			return
		}
		if !active {
			a.fail(w, r, invalid("vehicle_id", "INACTIVE", "The vehicle is inactive."))
			return
		}
	}
	totalWeight := decimal.Zero
	for _, stop := range req.Stops {
		var status string
		var weight decimal.Decimal
		var orderID string
		if err := a.pool.QueryRow(r.Context(), `
			SELECT status, COALESCE(gross_weight,0), order_id::text FROM deliveries
			WHERE tenant_id=$1 AND id=$2`, tenantID, stop.DeliveryID).Scan(&status, &weight, &orderID); err != nil {
			a.fail(w, r, invalid("stops", "NOT_FOUND", "A delivery was not found."))
			return
		}
		if status == "cancelled" || status == "delivered" {
			a.fail(w, r, invalid("stops", "INVALID_STATE", "Delivered or cancelled deliveries cannot be routed."))
			return
		}
		var existing int
		if err := a.pool.QueryRow(r.Context(), `
			SELECT count(*) FROM delivery_run_stops s
			JOIN delivery_runs r ON r.tenant_id=s.tenant_id AND r.id=s.run_id
			WHERE s.tenant_id=$1 AND s.delivery_id=$2 AND r.status IN ('planned','dispatched')`,
			tenantID, stop.DeliveryID).Scan(&existing); err != nil {
			a.fail(w, r, err)
			return
		}
		if existing > 0 {
			a.fail(w, r, invalid("stops", "ALREADY_ROUTED", "A delivery is already on an active route."))
			return
		}
		totalWeight = totalWeight.Add(weight)
	}
	if capacity.GreaterThan(decimal.Zero) && totalWeight.GreaterThan(capacity) {
		a.fail(w, r, invalid("vehicle_id", "CAPACITY_EXCEEDED", "Route weight exceeds the vehicle capacity."))
		return
	}
	var runID, runNumber string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		generated, err := numbering.Next(r.Context(), tx, tenantID, "delivery_run", "RUN-", 5)
		if err != nil {
			return err
		}
		runNumber = generated
		driver := strings.TrimSpace(req.DriverName)
		if driver == "" && req.VehicleID != "" {
			_ = tx.QueryRow(r.Context(), `SELECT COALESCE(driver_name,'') FROM vehicles WHERE tenant_id=$1 AND id=$2`,
				tenantID, req.VehicleID).Scan(&driver)
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO delivery_runs (tenant_id, run_number, run_date, vehicle_id, driver_name,
			  total_weight, notes, created_by)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8) RETURNING id`,
			tenantID, runNumber, date.Format("2006-01-02"), req.VehicleID, driver,
			totalWeight.StringFixed(4), nullIfEmpty(req.Notes), p.User.ID).Scan(&runID); err != nil {
			return err
		}
		for index, stop := range req.Stops {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO delivery_run_stops (tenant_id, run_id, delivery_id, sequence, eta, notes)
				VALUES ($1,$2,$3,$4,NULLIF($5,''),NULLIF($6,''))`,
				tenantID, runID, stop.DeliveryID, index+1, stop.ETA, stop.Notes); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "delivery.run_created", EntityType: "delivery_run", EntityID: &runID,
			After:         map[string]any{"stops": len(req.Stops), "weight": totalWeight.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": runID, "run_number": runNumber,
		"total_weight": totalWeight.StringFixed(2)}, nil)
}

func (a *API) handleGetDeliveryRun(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var number, runDate, vehicleID, vehicleName, driver, status, notes string
	var weight decimal.Decimal
	if err := a.pool.QueryRow(r.Context(), `
		SELECT r.run_number, r.run_date::text, COALESCE(r.vehicle_id::text,''), COALESCE(v.name,''),
		       r.driver_name, r.status, r.total_weight, COALESCE(r.notes,'')
		FROM delivery_runs r LEFT JOIN vehicles v ON v.tenant_id=r.tenant_id AND v.id=r.vehicle_id
		WHERE r.tenant_id=$1 AND r.id=$2`, p.ActiveTenant.ID, id).
		Scan(&number, &runDate, &vehicleID, &vehicleName, &driver, &status, &weight, &notes); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT s.id, s.delivery_id, d.delivery_number, s.sequence, COALESCE(s.eta,''),
		       COALESCE(s.notes,''), s.status, d.status, o.order_number, c.name, COALESCE(d.gross_weight,0)::text
		FROM delivery_run_stops s
		JOIN deliveries d ON d.tenant_id=s.tenant_id AND d.id=s.delivery_id
		JOIN sales_orders o ON o.tenant_id=d.tenant_id AND o.id=d.order_id
		JOIN customers c ON c.tenant_id=o.tenant_id AND c.id=o.customer_id
		WHERE s.tenant_id=$1 AND s.run_id=$2 ORDER BY s.sequence`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	stops := []map[string]any{}
	for rows.Next() {
		var stopID, deliveryID, deliveryNumber, eta, stopNotes, stopStatus, deliveryStatus, orderNumber, customer, stopWeight string
		var sequence int
		if err := rows.Scan(&stopID, &deliveryID, &deliveryNumber, &sequence, &eta, &stopNotes,
			&stopStatus, &deliveryStatus, &orderNumber, &customer, &stopWeight); err != nil {
			a.fail(w, r, err)
			return
		}
		stops = append(stops, map[string]any{"id": stopID, "delivery_id": deliveryID,
			"delivery_number": deliveryNumber, "sequence": sequence, "eta": eta,
			"notes": stopNotes, "status": stopStatus, "delivery_status": deliveryStatus,
			"order_number": orderNumber, "customer_name": customer, "weight": stopWeight})
	}
	writeData(w, http.StatusOK, map[string]any{"id": id, "run_number": number, "run_date": runDate,
		"vehicle_id": vehicleID, "vehicle_name": vehicleName, "driver_name": driver,
		"status": status, "total_weight": weight.StringFixed(2), "notes": notes, "stops": stops}, nil)
}

func (a *API) handleDeliveryRunAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
		return
	}
	id := r.PathValue("id")
	action := r.PathValue("action")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	status := map[string]string{"dispatch": "dispatched", "complete": "completed", "cancel": "cancelled"}[action]
	if status == "" {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE delivery_runs SET status=$3, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 AND status <> 'completed' AND status <> 'cancelled'`,
		tenantID, id, status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, invalid("status", "INVALID_STATE", "This route can no longer change status."))
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "delivery.run_" + status, EntityType: "delivery_run", EntityID: &id,
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusOK, map[string]string{"status": status}, nil)
}

var _ = time.Now
