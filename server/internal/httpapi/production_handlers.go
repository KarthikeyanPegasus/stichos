package httpapi

import (
	"context"
	"net/http"
	"strconv"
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

type routeStage struct {
	ID           string `json:"id"`
	StageCode    string `json:"stage_code"`
	Name         string `json:"name"`
	Sequence     int    `json:"sequence"`
	QCRequired   bool   `json:"qc_required"`
	DurationMins int    `json:"expected_duration_minutes"`
}

type productionRoute struct {
	ID     string       `json:"id"`
	Code   string       `json:"code"`
	Name   string       `json:"name"`
	Status string       `json:"status"`
	Stages []routeStage `json:"stages"`
}

func (a *API) handleListRoutes(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT rr.id, rr.code, rr.name, rr.status, rs.id, rs.stage_code, rs.name, rs.sequence,
		       rs.qc_required, rs.expected_duration_minutes
		FROM production_routes rr
		LEFT JOIN production_route_stages rs ON rs.tenant_id=rr.tenant_id AND rs.route_id=rr.id
		WHERE rr.tenant_id=$1 ORDER BY rr.name, rs.sequence`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	byID := map[string]*productionRoute{}
	order := []string{}
	for rows.Next() {
		var id, code, name, status string
		var stageID, stageCode, stageName *string
		var sequence *int
		var qc *bool
		var duration *int
		if err := rows.Scan(&id, &code, &name, &status, &stageID, &stageCode, &stageName, &sequence, &qc, &duration); err != nil {
			a.fail(w, r, err)
			return
		}
		route, ok := byID[id]
		if !ok {
			route = &productionRoute{ID: id, Code: code, Name: name, Status: status}
			byID[id] = route
			order = append(order, id)
		}
		if stageID != nil {
			route.Stages = append(route.Stages, routeStage{ID: *stageID, StageCode: *stageCode, Name: *stageName,
				Sequence: *sequence, QCRequired: qc != nil && *qc, DurationMins: valueOrZero(duration)})
		}
	}
	out := []productionRoute{}
	for _, id := range order {
		out = append(out, *byID[id])
	}
	writeData(w, http.StatusOK, out, nil)
}

func valueOrZero(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

type routeCreateRequest struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Stages []struct {
		Name         string `json:"name"`
		StageCode    string `json:"stage_code"`
		Sequence     int    `json:"sequence"`
		QCRequired   bool   `json:"qc_required"`
		DurationMins int    `json:"expected_duration_minutes"`
		WorkCenterID string `json:"work_center_id"`
	} `json:"stages"`
}

func (a *API) handleCreateRoute(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.create") {
		return
	}
	var req routeCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 160 {
		a.fail(w, r, invalid("name", "REQUIRED", "Route name is required."))
		return
	}
	if len(req.Stages) == 0 || len(req.Stages) > 30 {
		a.fail(w, r, invalid("stages", "OUT_OF_RANGE", "A route needs between 1 and 30 stages."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var routeID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		code := strings.ToUpper(strings.TrimSpace(req.Code))
		if code == "" {
			generated, err := numbering.Next(r.Context(), tx, tenantID, "route", "RTE-", 3)
			if err != nil {
				return err
			}
			code = generated
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO production_routes (tenant_id, code, name) VALUES ($1,$2,$3) RETURNING id`,
			tenantID, code, req.Name).Scan(&routeID); err != nil {
			return err
		}
		for i, stage := range req.Stages {
			if strings.TrimSpace(stage.Name) == "" {
				return invalid("stages", "REQUIRED", "Each stage needs a name.")
			}
			stageCode := strings.ToUpper(strings.TrimSpace(stage.StageCode))
			if stageCode == "" {
				stageCode = "STAGE-" + decimal.NewFromInt(int64(i+1)).String()
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO production_route_stages
					(tenant_id, route_id, stage_code, name, sequence, qc_required, expected_duration_minutes, work_center_id)
				VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,'')::uuid)`,
				tenantID, routeID, stageCode, strings.TrimSpace(stage.Name), i+1, stage.QCRequired, stage.DurationMins, stage.WorkCenterID); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "production_route.created", EntityType: "production_route", EntityID: &routeID,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A route with this code already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": routeID}, nil)
}

// ---------------------------------------------------------------------------
// Work orders
// ---------------------------------------------------------------------------

type workOrderStage struct {
	ID                 string  `json:"id"`
	StageCode          string  `json:"stage_code"`
	Name               string  `json:"name"`
	Sequence           int     `json:"sequence"`
	PlannedQuantity    string  `json:"planned_quantity"`
	InputQuantity      string  `json:"input_quantity"`
	GoodQuantity       string  `json:"good_quantity"`
	ReworkQuantity     string  `json:"rework_quantity"`
	RejectQuantity     string  `json:"reject_quantity"`
	Status             string  `json:"status"`
	AssignedWorkerID   *string `json:"assigned_worker_id,omitempty"`
	AssignedWorkerName *string `json:"assigned_worker_name,omitempty"`
}

type variantBreakdownLine struct {
	ProductID   string `json:"product_id,omitempty"`
	VariantID   string `json:"variant_id,omitempty"`
	VariantCode string `json:"variant_code,omitempty"`
	Size        string `json:"size,omitempty"`
	Color       string `json:"color,omitempty"`
	Description string `json:"description"`
	Quantity    string `json:"quantity"`
	Unit        string `json:"unit"`
}

type workOrder struct {
	ID                string                 `json:"id"`
	WorkOrderNumber   string                 `json:"work_order_number"`
	SalesOrderID      *string                `json:"sales_order_id,omitempty"`
	Description       string                 `json:"description"`
	ProductID         *string                `json:"product_id,omitempty"`
	VariantID         *string                `json:"variant_id,omitempty"`
	Size              *string                `json:"size,omitempty"`
	Color             *string                `json:"color,omitempty"`
	TargetQuantity    string                 `json:"target_quantity"`
	CompletedQuantity string                 `json:"completed_quantity"`
	RejectedQuantity  string                 `json:"rejected_quantity"`
	RouteID           *string                `json:"route_id,omitempty"`
	PlannedStart      *string                `json:"planned_start,omitempty"`
	PlannedEnd        *string                `json:"planned_end,omitempty"`
	Status            string                 `json:"status"`
	Priority          string                 `json:"priority"`
	Notes             *string                `json:"notes,omitempty"`
	Version           int                    `json:"version"`
	CreatedAt         time.Time              `json:"created_at"`
	Stages            []workOrderStage       `json:"stages,omitempty"`
	VariantBreakdown  []variantBreakdownLine `json:"variant_breakdown,omitempty"`
}

const workOrderSelect = `
	SELECT id, work_order_number, sales_order_id, description, product_id, variant_id, size, color,
	       target_quantity::text, completed_quantity::text, rejected_quantity::text, route_id,
	       planned_start::text, planned_end::text, status, priority, notes, version, created_at
	FROM work_orders`

func scanWorkOrder(row rowScanner) (workOrder, error) {
	var wo workOrder
	err := row.Scan(&wo.ID, &wo.WorkOrderNumber, &wo.SalesOrderID, &wo.Description, &wo.ProductID,
		&wo.VariantID, &wo.Size, &wo.Color, &wo.TargetQuantity, &wo.CompletedQuantity,
		&wo.RejectedQuantity, &wo.RouteID, &wo.PlannedStart, &wo.PlannedEnd, &wo.Status,
		&wo.Priority, &wo.Notes, &wo.Version, &wo.CreatedAt)
	return wo, err
}

func (a *API) loadWorkOrder(ctx context.Context, tenantID, id string) (workOrder, error) {
	wo, err := scanWorkOrder(a.pool.QueryRow(ctx, workOrderSelect+` WHERE tenant_id=$1 AND id=$2`, tenantID, id))
	if err != nil {
		return workOrder{}, err
	}
	rows, err := a.pool.Query(ctx, `
		SELECT ws.id, ws.stage_code, ws.name, ws.sequence, ws.planned_quantity::text,
		       ws.input_quantity::text, ws.good_quantity::text, ws.rework_quantity::text,
		       ws.reject_quantity::text, ws.status, ws.assigned_worker_id::text, w.name
		FROM work_order_stages ws
		LEFT JOIN workers w ON w.tenant_id = ws.tenant_id AND w.id = ws.assigned_worker_id
		WHERE ws.tenant_id=$1 AND ws.work_order_id=$2 ORDER BY ws.sequence`, tenantID, id)
	if err != nil {
		return workOrder{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var s workOrderStage
		if err := rows.Scan(&s.ID, &s.StageCode, &s.Name, &s.Sequence, &s.PlannedQuantity,
			&s.InputQuantity, &s.GoodQuantity, &s.ReworkQuantity, &s.RejectQuantity, &s.Status,
			&s.AssignedWorkerID, &s.AssignedWorkerName); err != nil {
			return workOrder{}, err
		}
		wo.Stages = append(wo.Stages, s)
	}
	if err := rows.Err(); err != nil {
		return workOrder{}, err
	}
	rows.Close()
	if wo.SalesOrderID != nil {
		breakdownRows, err := a.pool.Query(ctx, `
			SELECT COALESCE(product_id::text,''), COALESCE(variant_id::text,''), COALESCE(variant_code,''),
			       COALESCE(size,''), COALESCE(color,''), description, sum(quantity)::text, unit
			FROM sales_order_lines
			WHERE tenant_id=$1 AND order_id=$2
			GROUP BY product_id, variant_id, variant_code, size, color, description, unit
			ORDER BY min(sort_order), description`, tenantID, *wo.SalesOrderID)
		if err != nil {
			return workOrder{}, err
		}
		for breakdownRows.Next() {
			var line variantBreakdownLine
			if err := breakdownRows.Scan(&line.ProductID, &line.VariantID, &line.VariantCode,
				&line.Size, &line.Color, &line.Description, &line.Quantity, &line.Unit); err != nil {
				breakdownRows.Close()
				return workOrder{}, err
			}
			wo.VariantBreakdown = append(wo.VariantBreakdown, line)
		}
		if err := breakdownRows.Err(); err != nil {
			breakdownRows.Close()
			return workOrder{}, err
		}
		breakdownRows.Close()
	}
	return wo, nil
}

type workOrderCreateRequest struct {
	SalesOrderID   string `json:"sales_order_id"`
	Description    string `json:"description"`
	ProductID      string `json:"product_id"`
	VariantID      string `json:"variant_id"`
	Size           string `json:"size"`
	Color          string `json:"color"`
	TargetQuantity string `json:"target_quantity"`
	RouteID        string `json:"route_id"`
	PlannedStart   string `json:"planned_start"`
	PlannedEnd     string `json:"planned_end"`
	Priority       string `json:"priority"`
	Notes          string `json:"notes"`
}

func (a *API) handleCreateWorkOrder(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.create") {
		return
	}
	var req workOrderCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Description = strings.TrimSpace(req.Description)
	if req.Description == "" || len(req.Description) > 300 {
		a.fail(w, r, invalid("description", "REQUIRED", "Work order description is required."))
		return
	}
	target, err := parseDecimal(req.TargetQuantity, "target_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Priority == "" {
		req.Priority = "normal"
	}
	switch req.Priority {
	case "low", "normal", "high", "urgent":
	default:
		a.fail(w, r, invalid("priority", "INVALID", "Priority must be low, normal, high or urgent."))
		return
	}
	tenantID := p.ActiveTenant.ID
	if strings.TrimSpace(req.SalesOrderID) != "" {
		if _, err := uuid.Parse(req.SalesOrderID); err != nil {
			a.fail(w, r, invalid("sales_order_id", "INVALID", "Select a valid sales order."))
			return
		}
	}
	variant, err := resolveVariantFields(r.Context(), a.pool, tenantID, req.ProductID, req.VariantID, req.Size, req.Color)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	req.ProductID, req.VariantID, req.Size, req.Color = variant.ProductID, variant.VariantID, variant.Size, variant.Color
	if strings.TrimSpace(req.RouteID) == "" {
		req.RouteID = a.tenantPreferenceString(r, tenantID, "production.default_route_id")
	}
	var plannedStart, plannedEnd *time.Time
	if req.PlannedStart != "" {
		d, err := parseDate(req.PlannedStart, "planned_start")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		plannedStart = &d
	}
	if req.PlannedEnd != "" {
		d, err := parseDate(req.PlannedEnd, "planned_end")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		plannedEnd = &d
	}
	if plannedStart != nil && plannedEnd != nil && plannedEnd.Before(*plannedStart) {
		a.fail(w, r, invalid("planned_end", "DATE_ORDER", "Planned end must not precede planned start."))
		return
	}

	var woID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if req.SalesOrderID != "" {
			var orderStatus string
			if err := tx.QueryRow(r.Context(), `
				SELECT status FROM sales_orders WHERE tenant_id=$1 AND id=$2 FOR KEY SHARE`,
				tenantID, req.SalesOrderID).Scan(&orderStatus); err != nil {
				if err == pgx.ErrNoRows {
					return invalid("sales_order_id", "NOT_FOUND", "Sales order was not found.")
				}
				return err
			}
			if orderStatus == "cancelled" || orderStatus == "closed" {
				return invalid("sales_order_id", "INVALID_STATE", "Work orders cannot be created for a cancelled or closed order.")
			}
		}
		number, err := numbering.Next(r.Context(), tx, tenantID, "work_order", "WO-", 5)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO work_orders
				(tenant_id, work_order_number, sales_order_id, description, product_id, variant_id, size, color,
				 target_quantity, route_id, planned_start, planned_end, status, priority, notes, created_by)
			VALUES ($1,$2,NULLIF($3,'')::uuid,$4,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,NULLIF($7,''),NULLIF($8,''),
			        $9,NULLIF($10,'')::uuid,$11,$12,'draft',$13,$14,$15)
			RETURNING id`,
			tenantID, number, req.SalesOrderID, req.Description, req.ProductID, req.VariantID,
			req.Size, req.Color, target.String(), req.RouteID, plannedStart, plannedEnd,
			req.Priority, nullIfEmpty(req.Notes), p.User.ID).Scan(&woID); err != nil {
			return err
		}
		if req.RouteID != "" {
			rows, err := tx.Query(r.Context(), `
				SELECT id, stage_code, name, sequence, work_center_id FROM production_route_stages
				WHERE tenant_id=$1 AND route_id=$2 ORDER BY sequence`, tenantID, req.RouteID)
			if err != nil {
				return err
			}
			type stage struct {
				id, code, name string
				seq            int
				workCenter     *string
			}
			var stages []stage
			for rows.Next() {
				var st stage
				if err := rows.Scan(&st.id, &st.code, &st.name, &st.seq, &st.workCenter); err != nil {
					rows.Close()
					return err
				}
				stages = append(stages, st)
			}
			rows.Close()
			if len(stages) == 0 {
				return invalid("route_id", "NOT_FOUND", "Route was not found or has no stages.")
			}
			for _, st := range stages {
				if _, err := tx.Exec(r.Context(), `
					INSERT INTO work_order_stages
						(tenant_id, work_order_id, route_stage_id, stage_code, name, sequence,
						 planned_quantity, planned_start, planned_end, work_center_id)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
					tenantID, woID, st.id, st.code, st.name, st.seq, target.String(), plannedStart, plannedEnd, st.workCenter); err != nil {
					return err
				}
			}
		} else {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO work_order_stages
					(tenant_id, work_order_id, stage_code, name, sequence, planned_quantity, planned_start, planned_end)
				VALUES ($1,$2,'PROD','Production',1,$3,$4,$5)`,
				tenantID, woID, target.String(), plannedStart, plannedEnd); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "work_order.created", EntityType: "work_order", EntityID: &woID,
			After:         map[string]any{"target_quantity": target.String()},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	wo, err := a.loadWorkOrder(r.Context(), tenantID, woID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, wo, nil)
}

func (a *API) handleListWorkOrders(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	rows, err := a.pool.Query(r.Context(), workOrderSelect+`
		WHERE tenant_id=$1 AND ($2='' OR status=$2)
		ORDER BY created_at DESC LIMIT 100`, p.ActiveTenant.ID, status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []workOrder{}
	for rows.Next() {
		wo, err := scanWorkOrder(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, wo)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleGetWorkOrder(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	wo, err := a.loadWorkOrder(r.Context(), p.ActiveTenant.ID, id)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, wo, nil)
}

func (a *API) handleWorkOrderAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	action := r.PathValue("action")
	var current string
	if err := a.pool.QueryRow(r.Context(), `SELECT status FROM work_orders WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id).Scan(&current); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, errNotFound)
			return
		}
		a.fail(w, r, err)
		return
	}
	next := ""
	switch action {
	case "release":
		if current == "draft" || current == "planned" {
			next = "released"
		}
	case "start":
		if current == "released" {
			next = "in_progress"
		}
	case "complete":
		if current == "in_progress" || current == "partially_completed" {
			next = "completed"
		}
	case "cancel":
		if current == "draft" || current == "planned" || current == "released" {
			next = "cancelled"
		}
	}
	if next == "" {
		a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Work order cannot move to "+action+" from "+current+"."))
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		set := "status=$3, version=version+1"
		args := []any{tenantID, id, next}
		if next == "in_progress" {
			set += ", actual_start=COALESCE(actual_start, now())"
		}
		if next == "completed" {
			set += ", actual_end=now()"
		}
		if _, err := tx.Exec(r.Context(), `UPDATE work_orders SET `+set+` WHERE tenant_id=$1 AND id=$2`, args...); err != nil {
			return err
		}
		if next == "released" {
			if _, err := tx.Exec(r.Context(), `
				UPDATE work_order_stages SET status='ready'
				WHERE tenant_id=$1 AND work_order_id=$2 AND sequence=1`, tenantID, id); err != nil {
				return err
			}
		}
		if next == "in_progress" {
			if _, err := tx.Exec(r.Context(), `
				UPDATE work_order_stages SET status='in_progress', actual_start=COALESCE(actual_start, now())
				WHERE tenant_id=$1 AND work_order_id=$2 AND sequence=1`, tenantID, id); err != nil {
				return err
			}
		}
		if next == "completed" {
			if _, err := tx.Exec(r.Context(), `
				UPDATE work_order_stages SET status='completed', actual_end=COALESCE(actual_end, now())
				WHERE tenant_id=$1 AND work_order_id=$2`, tenantID, id); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
				VALUES ($1,'production.work_order.completed','work_order',$2,$3)`,
				tenantID, id, map[string]any{"work_order_id": id}); err != nil {
				return err
			}
		}
		if next == "released" {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
				VALUES ($1,'production.work_order.released','work_order',$2,$3)`,
				tenantID, id, map[string]any{"work_order_id": id}); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "work_order." + next, EntityType: "work_order", EntityID: &id,
			Before: map[string]any{"status": current}, After: map[string]any{"status": next},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	wo, err := a.loadWorkOrder(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, wo, nil)
}

// ---------------------------------------------------------------------------
// Production entries and daily summary
// ---------------------------------------------------------------------------

type productionEntry struct {
	ID               string    `json:"id"`
	EntryNumber      string    `json:"entry_number"`
	WorkOrderID      string    `json:"work_order_id"`
	WorkOrderNumber  string    `json:"work_order_number"`
	WorkOrderStageID *string   `json:"work_order_stage_id,omitempty"`
	StageName        *string   `json:"stage_name,omitempty"`
	ProductionDate   string    `json:"production_date"`
	InputQuantity    string    `json:"input_quantity"`
	GoodQuantity     string    `json:"good_quantity"`
	RejectQuantity   string    `json:"reject_quantity"`
	ReworkQuantity   string    `json:"rework_quantity"`
	HoursWorked      string    `json:"hours_worked"`
	Unit             string    `json:"unit"`
	MachineID        *string   `json:"machine_id,omitempty"`
	MachineName      *string   `json:"machine_name,omitempty"`
	ShiftID          *string   `json:"shift_id,omitempty"`
	ShiftName        *string   `json:"shift_name,omitempty"`
	Notes            *string   `json:"notes,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

const productionEntrySelect = `
	SELECT e.id, e.entry_number, e.work_order_id, wo.work_order_number, e.work_order_stage_id,
	       ws.name, e.production_date::text, e.input_quantity::text, e.good_quantity::text,
	       e.reject_quantity::text, e.rework_quantity::text, e.hours_worked::text, e.unit,
	       e.machine_id, m.name, e.shift_id, sh.name, e.notes, e.created_at
	FROM production_entries e
	JOIN work_orders wo ON wo.tenant_id=e.tenant_id AND wo.id=e.work_order_id
	LEFT JOIN work_order_stages ws ON ws.tenant_id=e.tenant_id AND ws.id=e.work_order_stage_id
	LEFT JOIN machines m ON m.tenant_id=e.tenant_id AND m.id=e.machine_id
	LEFT JOIN tenant_shifts sh ON sh.tenant_id=e.tenant_id AND sh.id=e.shift_id`

func scanProductionEntry(row rowScanner) (productionEntry, error) {
	var e productionEntry
	err := row.Scan(&e.ID, &e.EntryNumber, &e.WorkOrderID, &e.WorkOrderNumber, &e.WorkOrderStageID,
		&e.StageName, &e.ProductionDate, &e.InputQuantity, &e.GoodQuantity, &e.RejectQuantity,
		&e.ReworkQuantity, &e.HoursWorked, &e.Unit, &e.MachineID, &e.MachineName,
		&e.ShiftID, &e.ShiftName, &e.Notes, &e.CreatedAt)
	return e, err
}

func (a *API) handleListProductionEntries(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	woID := strings.TrimSpace(r.URL.Query().Get("work_order_id"))
	date := strings.TrimSpace(r.URL.Query().Get("date"))
	rows, err := a.pool.Query(r.Context(), productionEntrySelect+`
		WHERE e.tenant_id=$1
		  AND (NULLIF($2,'')::uuid IS NULL OR e.work_order_id=NULLIF($2,'')::uuid)
		  AND (NULLIF($3,'')::date IS NULL OR e.production_date=NULLIF($3,'')::date)
		ORDER BY e.production_date DESC, e.created_at DESC LIMIT 300`, p.ActiveTenant.ID, woID, date)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []productionEntry{}
	for rows.Next() {
		e, err := scanProductionEntry(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, e)
	}
	writeData(w, http.StatusOK, out, nil)
}

type productionEntryRequest struct {
	WorkOrderID      string `json:"work_order_id"`
	WorkOrderStageID string `json:"work_order_stage_id"`
	WorkerID         string `json:"worker_id"`
	MachineID        string `json:"machine_id"`
	ShiftID          string `json:"shift_id"`
	Unit             string `json:"unit"`
	ProductionDate   string `json:"production_date"`
	InputQuantity    string `json:"input_quantity"`
	GoodQuantity     string `json:"good_quantity"`
	RejectQuantity   string `json:"reject_quantity"`
	ReworkQuantity   string `json:"rework_quantity"`
	HoursWorked      string `json:"hours_worked"`
	Notes            string `json:"notes"`
}

type productionEntryValues struct {
	req      productionEntryRequest
	date     time.Time
	good     decimal.Decimal
	reject   decimal.Decimal
	rework   decimal.Decimal
	inputQty decimal.Decimal
	hours    decimal.Decimal
}

func (a *API) validateProductionEntry(r *http.Request, tenantID string, req productionEntryRequest) (productionEntryValues, error) {
	var v productionEntryValues
	if _, err := uuid.Parse(req.WorkOrderID); err != nil {
		return v, invalid("work_order_id", "INVALID", "Select a valid work order.")
	}
	if strings.TrimSpace(req.WorkerID) == "" &&
		a.tenantPreferenceBool(r, tenantID, "production.entry_requires_worker", false) {
		return v, invalid("worker_id", "REQUIRED", "This workspace requires a worker on every production entry.")
	}
	date, err := parseDate(req.ProductionDate, "production_date")
	if err != nil {
		return v, err
	}
	for _, f := range []*string{&req.InputQuantity, &req.GoodQuantity, &req.RejectQuantity, &req.ReworkQuantity} {
		if strings.TrimSpace(*f) == "" {
			*f = "0"
		}
	}
	good, err := parseDecimal(req.GoodQuantity, "good_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		return v, err
	}
	reject, err := parseDecimal(req.RejectQuantity, "reject_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		return v, err
	}
	rework, err := parseDecimal(req.ReworkQuantity, "rework_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		return v, err
	}
	inputQty, err := parseDecimal(req.InputQuantity, "input_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		return v, err
	}
	hours := decimal.Zero
	if strings.TrimSpace(req.HoursWorked) != "" {
		hours, err = parseDecimal(req.HoursWorked, "hours_worked", decimal.Zero, decimal.NewFromInt(1000), true)
		if err != nil {
			return v, err
		}
	}
	if good.Add(reject).Add(rework).IsZero() {
		return v, invalid("good_quantity", "REQUIRED", "Enter at least one output or reject quantity.")
	}
	if inputQty.GreaterThan(decimal.Zero) && good.Add(reject).Add(rework).GreaterThan(inputQty) {
		return v, invalid("input_quantity", "INVALID", "Good, reject and rework quantities cannot exceed input quantity.")
	}
	if req.Unit == "" {
		req.Unit = "pcs"
	}
	switch req.Unit {
	case "rolls", "kg", "pcs":
	default:
		return v, invalid("unit", "INVALID", "Unit must be rolls, kg or pcs.")
	}
	if req.MachineID != "" {
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM machines WHERE tenant_id=$1 AND id=$2)`,
			tenantID, req.MachineID).Scan(&exists); err != nil || !exists {
			return v, invalid("machine_id", "NOT_FOUND", "Machine was not found.")
		}
	}
	if req.ShiftID != "" {
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM tenant_shifts WHERE tenant_id=$1 AND id=$2)`,
			tenantID, req.ShiftID).Scan(&exists); err != nil || !exists {
			return v, invalid("shift_id", "NOT_FOUND", "Shift was not found.")
		}
	}
	v.req, v.date, v.good, v.reject, v.rework, v.inputQty, v.hours =
		req, date, good, reject, rework, inputQty, hours
	return v, nil
}

func insertProductionEntry(ctx context.Context, tx pgx.Tx, tenantID, userID string, v productionEntryValues) (string, error) {
	var entryID string
	var target decimal.Decimal
	var woStatus string
	var productID, salesOrderID *string
	if err := tx.QueryRow(ctx, `
		SELECT target_quantity, status, product_id::text, sales_order_id::text
		FROM work_orders WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
		tenantID, v.req.WorkOrderID).Scan(&target, &woStatus, &productID, &salesOrderID); err != nil {
		return "", err
	}
	if woStatus == "cancelled" || woStatus == "closed" {
		return "", invalid("work_order_id", "INVALID_STATE", "Production cannot be recorded against a cancelled or closed work order.")
	}
	if salesOrderID != nil {
		var orderStatus string
		if err := tx.QueryRow(ctx, `
			SELECT status FROM sales_orders WHERE tenant_id=$1 AND id=$2 FOR KEY SHARE`,
			tenantID, *salesOrderID).Scan(&orderStatus); err != nil {
			return "", err
		}
		if orderStatus == "cancelled" || orderStatus == "closed" {
			return "", invalid("work_order_id", "INVALID_STATE", "Production cannot be recorded for a cancelled or closed sales order.")
		}
	}
	if v.req.WorkOrderStageID != "" {
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM work_order_stages WHERE tenant_id=$1 AND work_order_id=$2 AND id=$3)`,
			tenantID, v.req.WorkOrderID, v.req.WorkOrderStageID).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return "", invalid("work_order_stage_id", "NOT_FOUND", "Stage was not found on this work order.")
		}
	}
	if v.req.WorkerID != "" {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workers WHERE tenant_id=$1 AND id=$2)`,
			tenantID, v.req.WorkerID).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return "", invalid("worker_id", "NOT_FOUND", "Worker was not found.")
		}
	}
	number, err := numbering.Next(ctx, tx, tenantID, "production_entry", "PE-", 5)
	if err != nil {
		return "", err
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO production_entries
			(tenant_id, entry_number, work_order_id, work_order_stage_id, worker_id, machine_id,
			 shift_id, unit, production_date, input_quantity, good_quantity, reject_quantity,
			 rework_quantity, hours_worked, notes, entered_by)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,
		        NULLIF($7,'')::uuid,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		RETURNING id`,
		tenantID, number, v.req.WorkOrderID, v.req.WorkOrderStageID, v.req.WorkerID, v.req.MachineID,
		v.req.ShiftID, v.req.Unit, v.date, v.inputQty.String(), v.good.String(), v.reject.String(),
		v.rework.String(), v.hours.String(), nullIfEmpty(v.req.Notes), userID).Scan(&entryID); err != nil {
		return "", err
	}
	if err := consumeProductionMaterials(ctx, tx, tenantID, userID, entryID, v.req.WorkOrderID,
		productID, v.good, v.date, correlationID(ctx)); err != nil {
		return "", err
	}
	if v.req.WorkOrderStageID != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE work_order_stages
			SET input_quantity=input_quantity+$4, good_quantity=good_quantity+$5,
			    reject_quantity=reject_quantity+$6, rework_quantity=rework_quantity+$7,
			    status='in_progress', actual_start=COALESCE(actual_start, now())
			WHERE tenant_id=$1 AND work_order_id=$2 AND id=$3`,
			tenantID, v.req.WorkOrderID, v.req.WorkOrderStageID,
			v.inputQty.String(), v.good.String(), v.reject.String(), v.rework.String()); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE work_orders
		SET completed_quantity=completed_quantity+$3, rejected_quantity=rejected_quantity+$4,
		    status=CASE WHEN completed_quantity+$3 >= target_quantity THEN 'completed'
		                WHEN completed_quantity+$3 > 0 THEN 'partially_completed'
		                ELSE 'in_progress' END,
		    actual_start=COALESCE(actual_start, now()),
		    version=version+1
		WHERE tenant_id=$1 AND id=$2`,
		tenantID, v.req.WorkOrderID, v.good.String(), v.reject.String()); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
		VALUES ($1,'production.entry_posted','production_entry',$2,$3)`,
		tenantID, entryID, map[string]any{"entry_id": entryID, "work_order_id": v.req.WorkOrderID,
			"good_quantity": v.good.String(), "reject_quantity": v.reject.String()}); err != nil {
		return "", err
	}
	return entryID, audit.Record(ctx, tx, audit.Entry{
		TenantID: &tenantID, ActorUserID: &userID,
		Action: "production.entry_posted", EntityType: "production_entry", EntityID: &entryID,
		After:         map[string]any{"good_quantity": v.good.String(), "reject_quantity": v.reject.String()},
		CorrelationID: correlationID(ctx),
	})
}

func (a *API) handleCreateProductionEntry(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.create") {
		return
	}
	var req productionEntryRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	values, err := a.validateProductionEntry(r, tenantID, req)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var entryID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		entryID, err = insertProductionEntry(r.Context(), tx, tenantID, p.User.ID, values)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	e, err := scanProductionEntry(a.pool.QueryRow(r.Context(), productionEntrySelect+`
		WHERE e.tenant_id=$1 AND e.id=$2`, tenantID, entryID))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, e, nil)
}

// handleBulkProductionEntries records up to 50 rows in one transaction. It is
// used by the supervisor quick grid and by offline queue flushes.
func (a *API) handleBulkProductionEntries(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.create") {
		return
	}
	var req struct {
		Entries []productionEntryRequest `json:"entries"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Entries) == 0 || len(req.Entries) > 50 {
		a.fail(w, r, invalid("entries", "OUT_OF_RANGE", "Submit between 1 and 50 production rows."))
		return
	}
	tenantID := p.ActiveTenant.ID
	values := make([]productionEntryValues, 0, len(req.Entries))
	for i, entry := range req.Entries {
		validated, err := a.validateProductionEntry(r, tenantID, entry)
		if err != nil {
			if verr, ok := err.(*validationError); ok && len(verr.Fields) > 0 {
				verr.Fields[0].Field = "entries[" + strconv.Itoa(i) + "]." + verr.Fields[0].Field
			}
			a.fail(w, r, err)
			return
		}
		values = append(values, validated)
	}
	ids := make([]string, 0, len(values))
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		for _, v := range values {
			id, err := insertProductionEntry(r.Context(), tx, tenantID, p.User.ID, v)
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	entries := make([]productionEntry, 0, len(ids))
	for _, id := range ids {
		e, err := scanProductionEntry(a.pool.QueryRow(r.Context(), productionEntrySelect+`
			WHERE e.tenant_id=$1 AND e.id=$2`, tenantID, id))
		if err != nil {
			a.fail(w, r, err)
			return
		}
		entries = append(entries, e)
	}
	writeData(w, http.StatusCreated, entries, nil)
}

func (a *API) handleProductionDailySummary(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	if from == "" {
		from = time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	}
	if to == "" {
		to = time.Now().Format("2006-01-02")
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT production_date::text, COALESCE(sum(good_quantity),0)::text,
		       COALESCE(sum(reject_quantity),0)::text, COALESCE(sum(rework_quantity),0)::text,
		       COALESCE(sum(hours_worked),0)::text, count(*)
		FROM production_entries
		WHERE tenant_id=$1 AND production_date BETWEEN $2 AND $3
		GROUP BY production_date ORDER BY production_date DESC`, p.ActiveTenant.ID, from, to)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var date, good, reject, rework, hours string
		var count int
		if err := rows.Scan(&date, &good, &reject, &rework, &hours, &count); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"date": date, "good": good, "reject": reject,
			"rework": rework, "hours": hours, "entries": count})
	}
	writeData(w, http.StatusOK, out, nil)
}

// ---------------------------------------------------------------------------
// Stage handoffs and WIP ageing
// ---------------------------------------------------------------------------

type stageHandoff struct {
	ID            string    `json:"id"`
	WorkOrderID   string    `json:"work_order_id"`
	FromStageID   string    `json:"from_stage_id"`
	FromStageName string    `json:"from_stage_name"`
	ToStageID     string    `json:"to_stage_id"`
	ToStageName   string    `json:"to_stage_name"`
	Quantity      string    `json:"quantity"`
	HandoffAt     time.Time `json:"handoff_at"`
	Notes         *string   `json:"notes,omitempty"`
}

func (a *API) handleListStageHandoffs(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT h.id, h.work_order_id, h.from_stage_id, fs.name, h.to_stage_id, ts.name,
		       h.quantity::text, h.handoff_at, h.notes
		FROM stage_handoffs h
		JOIN work_order_stages fs ON fs.tenant_id=h.tenant_id AND fs.id=h.from_stage_id
		JOIN work_order_stages ts ON ts.tenant_id=h.tenant_id AND ts.id=h.to_stage_id
		WHERE h.tenant_id=$1 AND h.work_order_id=$2 ORDER BY h.handoff_at DESC`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []stageHandoff{}
	for rows.Next() {
		var h stageHandoff
		if err := rows.Scan(&h.ID, &h.WorkOrderID, &h.FromStageID, &h.FromStageName,
			&h.ToStageID, &h.ToStageName, &h.Quantity, &h.HandoffAt, &h.Notes); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, h)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateStageHandoff(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.create") {
		return
	}
	workOrderID := r.PathValue("id")
	if _, err := uuid.Parse(workOrderID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		FromStageID string `json:"from_stage_id"`
		ToStageID   string `json:"to_stage_id"`
		Quantity    string `json:"quantity"`
		Notes       string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.FromStageID); err != nil {
		a.fail(w, r, invalid("from_stage_id", "INVALID", "Select a valid source stage."))
		return
	}
	if _, err := uuid.Parse(req.ToStageID); err != nil {
		a.fail(w, r, invalid("to_stage_id", "INVALID", "Select a valid destination stage."))
		return
	}
	qty, err := parseDecimal(req.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var handoffID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var woStatus string
		if err := tx.QueryRow(r.Context(), `
			SELECT status FROM work_orders WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, workOrderID).Scan(&woStatus); err != nil {
			if err == pgx.ErrNoRows {
				return errNotFound
			}
			return err
		}
		if woStatus != "in_progress" && woStatus != "partially_completed" {
			return invalid("status", "INVALID_STATE", "Start production before handing off output between stages.")
		}
		var fromSeq, toSeq int
		var good, fromInput decimal.Decimal
		var fromStatus string
		if err := tx.QueryRow(r.Context(), `
			SELECT sequence, good_quantity, input_quantity, status FROM work_order_stages
			WHERE tenant_id=$1 AND work_order_id=$2 AND id=$3 FOR UPDATE`,
			tenantID, workOrderID, req.FromStageID).Scan(&fromSeq, &good, &fromInput, &fromStatus); err != nil {
			if err == pgx.ErrNoRows {
				return invalid("from_stage_id", "NOT_FOUND", "Source stage was not found on this work order.")
			}
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			SELECT sequence FROM work_order_stages
			WHERE tenant_id=$1 AND work_order_id=$2 AND id=$3 FOR UPDATE`,
			tenantID, workOrderID, req.ToStageID).Scan(&toSeq); err != nil {
			if err == pgx.ErrNoRows {
				return invalid("to_stage_id", "NOT_FOUND", "Destination stage was not found on this work order.")
			}
			return err
		}
		if toSeq != fromSeq+1 {
			return invalid("to_stage_id", "INVALID_SEQUENCE", "Output can only be handed off to the immediately next stage.")
		}
		var already decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(sum(quantity),0) FROM stage_handoffs
			WHERE tenant_id=$1 AND work_order_id=$2 AND from_stage_id=$3`,
			tenantID, workOrderID, req.FromStageID).Scan(&already); err != nil {
			return err
		}
		available := good.Sub(already)
		if qty.GreaterThan(available) {
			return invalid("quantity", "OVER_HANDOFF", "Handoff quantity exceeds the stage output available after previous handoffs.")
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO stage_handoffs
				(tenant_id, work_order_id, from_stage_id, to_stage_id, quantity, accepted_by, notes)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
			tenantID, workOrderID, req.FromStageID, req.ToStageID, qty.String(),
			p.User.ID, nullIfEmpty(req.Notes)).Scan(&handoffID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE work_order_stages
			SET input_quantity=input_quantity+$4,
			    status=CASE WHEN status='pending' THEN 'ready' ELSE status END
			WHERE tenant_id=$1 AND work_order_id=$2 AND id=$3`,
			tenantID, workOrderID, req.ToStageID, qty.String()); err != nil {
			return err
		}
		if already.Add(qty).GreaterThanOrEqual(good) && good.GreaterThanOrEqual(fromInput) {
			if _, err := tx.Exec(r.Context(), `
				UPDATE work_order_stages
				SET status='completed', actual_end=COALESCE(actual_end, now())
				WHERE tenant_id=$1 AND work_order_id=$2 AND id=$3`,
				tenantID, workOrderID, req.FromStageID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'production.stage_handoff','work_order',$2,$3)`,
			tenantID, workOrderID, map[string]any{"work_order_id": workOrderID,
				"from_stage_id": req.FromStageID, "to_stage_id": req.ToStageID,
				"quantity": qty.String()}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "production.stage_handoff", EntityType: "work_order", EntityID: &workOrderID,
			After: map[string]any{"from_stage_id": req.FromStageID, "to_stage_id": req.ToStageID,
				"quantity": qty.String()}, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": handoffID}, nil)
}

type wipRow struct {
	WorkOrderID     string `json:"work_order_id"`
	WorkOrderNumber string `json:"work_order_number"`
	Description     string `json:"description"`
	StageID         string `json:"stage_id"`
	StageName       string `json:"stage_name"`
	Sequence        int    `json:"sequence"`
	InputQuantity   string `json:"input_quantity"`
	GoodQuantity    string `json:"good_quantity"`
	RejectQuantity  string `json:"reject_quantity"`
	ReworkQuantity  string `json:"rework_quantity"`
	WIPQuantity     string `json:"wip_quantity"`
	UnitRate        string `json:"unit_rate"`
	WIPValue        string `json:"wip_value"`
	AgeDays         int    `json:"age_days"`
	Status          string `json:"status"`
}

func (a *API) handleWIPAgeing(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT wo.id, wo.work_order_number, wo.description, ws.id, ws.name, ws.sequence,
		       ws.input_quantity::text, ws.good_quantity::text, ws.reject_quantity::text,
		       ws.rework_quantity::text,
		       GREATEST(ws.input_quantity - ws.good_quantity - ws.reject_quantity - ws.rework_quantity, 0)::text,
		       COALESCE((
		         SELECT sol.unit_rate FROM sales_order_lines sol
		         WHERE sol.tenant_id=wo.tenant_id AND sol.order_id=wo.sales_order_id
		         ORDER BY sol.sort_order LIMIT 1
		       ), (
		         SELECT p.default_sale_rate FROM products p
		         WHERE p.tenant_id=wo.tenant_id AND p.id=wo.product_id
		       ), 0)::text,
		       GREATEST(CURRENT_DATE - COALESCE(ws.actual_start::date, ws.planned_start, wo.created_at::date), 0),
		       ws.status
		FROM work_order_stages ws
		JOIN work_orders wo ON wo.tenant_id=ws.tenant_id AND wo.id=ws.work_order_id
		WHERE ws.tenant_id=$1
		  AND wo.status NOT IN ('completed','closed','cancelled')
		  AND ws.status NOT IN ('completed','cancelled','skipped')
		ORDER BY GREATEST(CURRENT_DATE - COALESCE(ws.actual_start::date, ws.planned_start, wo.created_at::date), 0) DESC,
		         wo.work_order_number, ws.sequence`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []wipRow{}
	total := decimal.Zero
	totalValue := decimal.Zero
	maxAge := 0
	bucketQty := map[string]decimal.Decimal{"0_2": decimal.Zero, "3_7": decimal.Zero, "8_14": decimal.Zero, "15_plus": decimal.Zero}
	bucketValue := map[string]decimal.Decimal{"0_2": decimal.Zero, "3_7": decimal.Zero, "8_14": decimal.Zero, "15_plus": decimal.Zero}
	bucketCount := map[string]int{"0_2": 0, "3_7": 0, "8_14": 0, "15_plus": 0}
	for rows.Next() {
		var row wipRow
		if err := rows.Scan(&row.WorkOrderID, &row.WorkOrderNumber, &row.Description, &row.StageID,
			&row.StageName, &row.Sequence, &row.InputQuantity, &row.GoodQuantity, &row.RejectQuantity,
			&row.ReworkQuantity, &row.WIPQuantity, &row.UnitRate, &row.AgeDays, &row.Status); err != nil {
			a.fail(w, r, err)
			return
		}
		qty := decimal.Zero
		if d, err := decimal.NewFromString(row.WIPQuantity); err == nil {
			qty = d
			total = total.Add(d)
		}
		if rate, err := decimal.NewFromString(row.UnitRate); err == nil {
			value := qty.Mul(rate)
			row.WIPValue = moneyString(value)
			totalValue = totalValue.Add(value)
		} else {
			row.WIPValue = "0.00"
		}
		if row.AgeDays > maxAge {
			maxAge = row.AgeDays
		}
		key := "15_plus"
		switch {
		case row.AgeDays <= 2:
			key = "0_2"
		case row.AgeDays <= 7:
			key = "3_7"
		case row.AgeDays <= 14:
			key = "8_14"
		}
		bucketCount[key]++
		if d, err := decimal.NewFromString(row.WIPQuantity); err == nil {
			bucketQty[key] = bucketQty[key].Add(d)
		}
		if d, err := decimal.NewFromString(row.WIPValue); err == nil {
			bucketValue[key] = bucketValue[key].Add(d)
		}
		out = append(out, row)
	}
	buckets := map[string]any{}
	for key := range bucketQty {
		buckets[key] = map[string]any{"count": bucketCount[key], "wip": moneyString(bucketQty[key]),
			"value": moneyString(bucketValue[key])}
	}
	writeData(w, http.StatusOK, out, map[string]any{
		"total_wip": moneyString(total), "total_wip_value": moneyString(totalValue),
		"max_age_days": maxAge, "rows": len(out), "buckets": buckets,
	})
}

func (a *API) handleUpdateRoute(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		a.fail(w, r, invalid("name", "REQUIRED", "Route name is required."))
		return
	}
	if req.Status == "" {
		req.Status = "active"
	}
	if req.Status != "active" && req.Status != "inactive" {
		a.fail(w, r, invalid("status", "INVALID", "Status must be active or inactive."))
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE production_routes SET name=$3, status=$4, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, req.Name, req.Status)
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

func (a *API) handleDeleteRoute(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.delete") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM production_routes WHERE tenant_id=$1 AND id=$2
		  AND NOT EXISTS (SELECT 1 FROM work_orders wo WHERE wo.tenant_id=$1 AND wo.route_id=$2)`,
		p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, invalid("route", "IN_USE_OR_MISSING", "Route was not found or is used by a work order."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleCopyProductionDay duplicates the most recent production day onto a new
// date. It is intended for supervisors repeating a shift setup.
func (a *API) handleCopyProductionDay(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.create") {
		return
	}
	var req struct {
		ProductionDate string `json:"production_date"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	target, err := parseDate(req.ProductionDate, "production_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var previous *string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT max(production_date)::text FROM production_entries
		WHERE tenant_id = $1 AND production_date < $2 AND status = 'posted'`,
		tenantID, target).Scan(&previous); err != nil || previous == nil {
		a.fail(w, r, invalid("production_date", "NOT_FOUND", "There is no earlier production day to copy."))
		return
	}
	type sourceEntry struct {
		WorkOrderID, StageID, WorkerID, MachineID, ShiftID, Unit, Input, Good, Reject, Rework, Hours, Notes *string
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT work_order_id::text, COALESCE(work_order_stage_id::text,''), COALESCE(worker_id::text,''),
		       COALESCE(machine_id::text,''), COALESCE(shift_id::text,''), unit,
		       input_quantity::text, good_quantity::text, reject_quantity::text,
		       rework_quantity::text, hours_worked::text, COALESCE(notes,'')
		FROM production_entries
		WHERE tenant_id = $1 AND production_date = $2 AND status = 'posted'
		ORDER BY created_at`, tenantID, *previous)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	entries := []sourceEntry{}
	for rows.Next() {
		var e sourceEntry
		if err := rows.Scan(&e.WorkOrderID, &e.StageID, &e.WorkerID, &e.MachineID, &e.ShiftID,
			&e.Unit, &e.Input, &e.Good, &e.Reject, &e.Rework, &e.Hours, &e.Notes); err != nil {
			a.fail(w, r, err)
			return
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	copied := 0
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		for _, e := range entries {
			number, err := numbering.Next(r.Context(), tx, tenantID, "production_entry", "PE-", 5)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO production_entries
					(tenant_id, entry_number, work_order_id, work_order_stage_id, worker_id, machine_id,
					 shift_id, unit, production_date, input_quantity, good_quantity, reject_quantity,
					 rework_quantity, hours_worked, notes, entered_by)
				VALUES ($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,
				        NULLIF($7,'')::uuid,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
				tenantID, number, *e.WorkOrderID, *e.StageID, *e.WorkerID, *e.MachineID, *e.ShiftID,
				*e.Unit, target, *e.Input, *e.Good, *e.Reject, *e.Rework, *e.Hours, *e.Notes, p.User.ID); err != nil {
				return err
			}
			copied++
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{
		"copied": copied, "from_date": *previous, "to_date": target.Format("2006-01-02"),
	}, nil)
}

func (a *API) handleAssignStageWorker(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.edit") {
		return
	}
	stageID := r.PathValue("id")
	if _, err := uuid.Parse(stageID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		WorkerID string `json:"worker_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.WorkerID = strings.TrimSpace(req.WorkerID)
	if req.WorkerID != "" {
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM workers WHERE tenant_id=$1 AND id=$2 AND status='active')`,
			p.ActiveTenant.ID, req.WorkerID).Scan(&exists); err != nil || !exists {
			a.fail(w, r, invalid("worker_id", "NOT_FOUND", "Worker was not found."))
			return
		}
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE work_order_stages SET assigned_worker_id=NULLIF($3,'')::uuid
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, stageID, req.WorkerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "assigned"}, nil)
}
