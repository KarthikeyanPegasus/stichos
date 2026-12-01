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

type workCenter struct {
	ID             string  `json:"id"`
	Code           string  `json:"code"`
	Name           string  `json:"name"`
	LocationID     *string `json:"location_id,omitempty"`
	CapacityPerDay string  `json:"capacity_per_day"`
	CapacityUnit   string  `json:"capacity_unit"`
	Status         string  `json:"status"`
}

func (a *API) handleListWorkCenters(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name, location_id, capacity_per_day::text, capacity_unit, status
		FROM work_centers WHERE tenant_id=$1 ORDER BY name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []workCenter{}
	for rows.Next() {
		var wc workCenter
		if err := rows.Scan(&wc.ID, &wc.Code, &wc.Name, &wc.LocationID, &wc.CapacityPerDay,
			&wc.CapacityUnit, &wc.Status); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, wc)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateWorkCenter(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.create") {
		return
	}
	var req struct {
		Code           string `json:"code"`
		Name           string `json:"name"`
		LocationID     string `json:"location_id"`
		CapacityPerDay string `json:"capacity_per_day"`
		CapacityUnit   string `json:"capacity_unit"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		a.fail(w, r, invalid("name", "REQUIRED", "Work center name is required."))
		return
	}
	capacity := decimal.Zero
	if strings.TrimSpace(req.CapacityPerDay) != "" {
		var err error
		capacity, err = parseDecimal(req.CapacityPerDay, "capacity_per_day", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if req.CapacityUnit == "" {
		req.CapacityUnit = "pcs"
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		code := strings.ToUpper(strings.TrimSpace(req.Code))
		if code == "" {
			generated, err := numbering.Next(r.Context(), tx, tenantID, "work_center", "WC-", 3)
			if err != nil {
				return err
			}
			code = generated
		}
		return tx.QueryRow(r.Context(), `
			INSERT INTO work_centers (tenant_id, code, name, location_id, capacity_per_day, capacity_unit)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6) RETURNING id`,
			tenantID, code, req.Name, req.LocationID, capacity.String(), req.CapacityUnit).Scan(&id)
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A work center with this code already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

func (a *API) handleProductionCapacity(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	from := time.Now().Format("2006-01-02")
	to := time.Now().AddDate(0, 0, 7).Format("2006-01-02")
	if value := r.URL.Query().Get("from"); value != "" {
		if _, err := parseDate(value, "from"); err != nil {
			a.fail(w, r, err)
			return
		}
		from = value
	}
	if value := r.URL.Query().Get("to"); value != "" {
		if _, err := parseDate(value, "to"); err != nil {
			a.fail(w, r, err)
			return
		}
		to = value
	}
	start, _ := time.Parse("2006-01-02", from)
	end, _ := time.Parse("2006-01-02", to)
	if end.Before(start) || end.Sub(start) > 366*24*time.Hour {
		a.fail(w, r, invalid("to", "OUT_OF_RANGE", "Capacity range must be at most 366 days."))
		return
	}
	days := end.Sub(start).Hours()/24 + 1
	rows, err := a.pool.Query(r.Context(), `
		SELECT wc.id, wc.code, wc.name, wc.capacity_per_day::text, wc.capacity_unit,
		       COALESCE(sum(ws.planned_quantity) FILTER (WHERE ws.id IS NOT NULL AND wo.id IS NOT NULL),0)::text
		FROM work_centers wc
		LEFT JOIN work_order_stages ws ON ws.tenant_id=wc.tenant_id AND ws.work_center_id=wc.id
		LEFT JOIN work_orders wo ON wo.tenant_id=ws.tenant_id AND wo.id=ws.work_order_id
		    AND wo.status NOT IN ('completed','closed','cancelled')
		WHERE wc.tenant_id=$1 AND wc.status='active'
		  AND (ws.id IS NULL OR (
		      (ws.planned_start IS NULL OR ws.planned_start <= $3::date)
		      AND (ws.planned_end IS NULL OR ws.planned_end >= $2::date)))
		GROUP BY wc.id, wc.code, wc.name, wc.capacity_per_day, wc.capacity_unit
		ORDER BY wc.name`, p.ActiveTenant.ID, from, to)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name, capacity, unit, load string
		if err := rows.Scan(&id, &code, &name, &capacity, &unit, &load); err != nil {
			a.fail(w, r, err)
			return
		}
		perDay := decimal.RequireFromString(capacity)
		capacityTotal := perDay.Mul(decimal.NewFromInt(int64(days)))
		loadValue := decimal.RequireFromString(load)
		utilization := decimal.Zero
		if capacityTotal.IsPositive() {
			utilization = loadValue.Div(capacityTotal).Mul(decimal.NewFromInt(100))
		}
		out = append(out, map[string]any{
			"work_center_id": id, "code": code, "name": name,
			"capacity_per_day": capacity, "capacity_unit": unit,
			"capacity": moneyString(capacityTotal), "planned_load": moneyString(loadValue),
			"utilization_percent": moneyString(utilization), "days": days,
		})
	}
	writeData(w, http.StatusOK, out, map[string]any{"from": from, "to": to})
}

// ---------------------------------------------------------------------------
// Outsourced operations
// ---------------------------------------------------------------------------

type outsourcedOperation struct {
	ID               string  `json:"id"`
	WorkOrderID      string  `json:"work_order_id"`
	WorkOrderNumber  string  `json:"work_order_number"`
	StageID          *string `json:"work_order_stage_id,omitempty"`
	StageName        *string `json:"stage_name,omitempty"`
	SupplierID       string  `json:"supplier_id"`
	SupplierName     string  `json:"supplier_name"`
	Operation        string  `json:"operation"`
	SentQuantity     string  `json:"sent_quantity"`
	SentDate         string  `json:"sent_date"`
	ChallanRef       *string `json:"challan_ref,omitempty"`
	ExpectedReturn   *string `json:"expected_return_date,omitempty"`
	ReturnedQuantity string  `json:"returned_quantity"`
	AcceptedQuantity string  `json:"accepted_quantity"`
	RejectedQuantity string  `json:"rejected_quantity"`
	Charges          string  `json:"charges"`
	Status           string  `json:"status"`
	Notes            *string `json:"notes,omitempty"`
}

func (a *API) handleListOutsourced(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	workOrderID := r.PathValue("id")
	if _, err := uuid.Parse(workOrderID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	out, err := a.loadOutsourced(r, p.ActiveTenant.ID, workOrderID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) loadOutsourced(r *http.Request, tenantID, workOrderID string) ([]outsourcedOperation, error) {
	rows, err := a.pool.Query(r.Context(), `
		SELECT o.id, o.work_order_id, wo.work_order_number, o.work_order_stage_id, ws.name,
		       o.supplier_id, s.name, o.operation, o.sent_quantity::text, o.sent_date::text,
		       o.challan_ref, o.expected_return_date::text, o.returned_quantity::text,
		       o.accepted_quantity::text, o.rejected_quantity::text, o.charges::text, o.status, o.notes
		FROM outsourced_operations o
		JOIN work_orders wo ON wo.tenant_id=o.tenant_id AND wo.id=o.work_order_id
		LEFT JOIN work_order_stages ws ON ws.tenant_id=o.tenant_id AND ws.id=o.work_order_stage_id
		JOIN suppliers s ON s.tenant_id=o.tenant_id AND s.id=o.supplier_id
		WHERE o.tenant_id=$1 AND o.work_order_id=$2 ORDER BY o.created_at DESC`, tenantID, workOrderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []outsourcedOperation{}
	for rows.Next() {
		var o outsourcedOperation
		if err := rows.Scan(&o.ID, &o.WorkOrderID, &o.WorkOrderNumber, &o.StageID, &o.StageName,
			&o.SupplierID, &o.SupplierName, &o.Operation, &o.SentQuantity, &o.SentDate,
			&o.ChallanRef, &o.ExpectedReturn, &o.ReturnedQuantity, &o.AcceptedQuantity,
			&o.RejectedQuantity, &o.Charges, &o.Status, &o.Notes); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (a *API) handleCreateOutsourced(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.create") {
		return
	}
	workOrderID := r.PathValue("id")
	if _, err := uuid.Parse(workOrderID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		WorkOrderStageID string `json:"work_order_stage_id"`
		SupplierID       string `json:"supplier_id"`
		Operation        string `json:"operation"`
		SentQuantity     string `json:"sent_quantity"`
		SentDate         string `json:"sent_date"`
		ChallanRef       string `json:"challan_ref"`
		ExpectedReturn   string `json:"expected_return_date"`
		Charges          string `json:"charges"`
		Notes            string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.SupplierID); err != nil {
		a.fail(w, r, invalid("supplier_id", "INVALID", "Select a valid supplier."))
		return
	}
	req.Operation = strings.TrimSpace(req.Operation)
	if req.Operation == "" {
		a.fail(w, r, invalid("operation", "REQUIRED", "Operation description is required."))
		return
	}
	sent, err := parseDecimal(req.SentQuantity, "sent_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	date, err := parseDate(req.SentDate, "sent_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var expected *time.Time
	if req.ExpectedReturn != "" {
		d, err := parseDate(req.ExpectedReturn, "expected_return_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		expected = &d
	}
	charges := decimal.Zero
	if strings.TrimSpace(req.Charges) != "" {
		charges, err = parseDecimal(req.Charges, "charges", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM work_orders WHERE tenant_id=$1 AND id=$2 AND status NOT IN ('cancelled','closed'))`,
			tenantID, workOrderID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return invalid("work_order_id", "NOT_FOUND", "Work order was not found or is closed.")
		}
		if req.WorkOrderStageID != "" {
			if _, err := uuid.Parse(req.WorkOrderStageID); err != nil {
				return invalid("work_order_stage_id", "INVALID", "Select a valid stage.")
			}
		}
		var supplierExists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM suppliers WHERE tenant_id=$1 AND id=$2)`,
			tenantID, req.SupplierID).Scan(&supplierExists); err != nil {
			return err
		}
		if !supplierExists {
			return invalid("supplier_id", "NOT_FOUND", "Supplier was not found.")
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO outsourced_operations
				(tenant_id, work_order_id, work_order_stage_id, supplier_id, operation,
				 sent_quantity, sent_date, challan_ref, expected_return_date, charges, notes)
			VALUES ($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
			tenantID, workOrderID, req.WorkOrderStageID, req.SupplierID, req.Operation,
			sent.String(), date, nullIfEmpty(req.ChallanRef), expected, charges.StringFixed(4),
			nullIfEmpty(req.Notes)).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "outsourced_operation.created", EntityType: "outsourced_operation", EntityID: &id,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

func (a *API) handleOutsourcedReturn(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.create") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		AcceptedQuantity string `json:"accepted_quantity"`
		RejectedQuantity string `json:"rejected_quantity"`
		Notes            string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	accepted, err := parseDecimal(defaultString(req.AcceptedQuantity, "0"), "accepted_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rejected, err := parseDecimal(defaultString(req.RejectedQuantity, "0"), "rejected_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if accepted.Add(rejected).IsZero() {
		a.fail(w, r, invalid("accepted_quantity", "REQUIRED", "Enter accepted or rejected quantity."))
		return
	}
	tenantID := p.ActiveTenant.ID
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var sent, returned, acceptedBefore, rejectedBefore decimal.Decimal
		var status string
		if err := tx.QueryRow(r.Context(), `
			SELECT sent_quantity, returned_quantity, accepted_quantity, rejected_quantity, status
			FROM outsourced_operations WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, id).Scan(&sent, &returned, &acceptedBefore, &rejectedBefore, &status); err != nil {
			if err == pgx.ErrNoRows {
				return errNotFound
			}
			return err
		}
		if status == "closed" || status == "cancelled" {
			return invalid("status", "INVALID_STATE", "This outsourced operation is closed.")
		}
		newReturned := returned.Add(accepted).Add(rejected)
		if newReturned.GreaterThan(sent) {
			return invalid("accepted_quantity", "OVER_RETURN", "Accepted plus rejected quantity exceeds the sent quantity.")
		}
		newStatus := "partially_returned"
		if newReturned.GreaterThanOrEqual(sent) {
			newStatus = "returned"
		}
		_, err := tx.Exec(r.Context(), `
			UPDATE outsourced_operations
			SET returned_quantity=$3, accepted_quantity=$4, rejected_quantity=$5, status=$6, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`,
			tenantID, id, newReturned.String(), acceptedBefore.Add(accepted).String(),
			rejectedBefore.Add(rejected).String(), newStatus)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"status": "returned"}, nil)
}
