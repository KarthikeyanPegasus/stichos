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

type qcTemplate struct {
	ID        string  `json:"id"`
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	StageName *string `json:"stage_name,omitempty"`
	Status    string  `json:"status"`
	Items     []struct {
		Label    string `json:"label"`
		ItemType string `json:"item_type"`
		Required bool   `json:"required"`
		Sequence int    `json:"sequence"`
	} `json:"items"`
}

func (a *API) handleListQCTemplates(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT t.id, t.code, t.name, t.stage_name, t.status, i.label, i.item_type, i.required, i.sequence
		FROM qc_templates t
		LEFT JOIN qc_template_items i ON i.tenant_id=t.tenant_id AND i.template_id=t.id
		WHERE t.tenant_id=$1 ORDER BY t.name, i.sequence`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []qcTemplate{}
	index := map[string]int{}
	for rows.Next() {
		var id, code, name, status string
		var stage *string
		var label, itemType *string
		var required *bool
		var sequence *int
		if err := rows.Scan(&id, &code, &name, &stage, &status, &label, &itemType, &required, &sequence); err != nil {
			a.fail(w, r, err)
			return
		}
		pos, ok := index[id]
		if !ok {
			out = append(out, qcTemplate{ID: id, Code: code, Name: name, StageName: stage, Status: status})
			pos = len(out) - 1
			index[id] = pos
		}
		if label != nil {
			out[pos].Items = append(out[pos].Items, struct {
				Label    string `json:"label"`
				ItemType string `json:"item_type"`
				Required bool   `json:"required"`
				Sequence int    `json:"sequence"`
			}{*label, *itemType, required != nil && *required, valueOrZero(sequence)})
		}
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateQCTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.create") {
		return
	}
	var req struct {
		Code      string `json:"code"`
		Name      string `json:"name"`
		StageName string `json:"stage_name"`
		Items     []struct {
			Label    string `json:"label"`
			ItemType string `json:"item_type"`
			Required bool   `json:"required"`
		} `json:"items"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Items) == 0 {
		a.fail(w, r, invalid("name", "REQUIRED", "Template name and at least one checklist item are required."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		code := strings.ToUpper(strings.TrimSpace(req.Code))
		if code == "" {
			generated, err := numbering.Next(r.Context(), tx, tenantID, "qc_template", "QC-", 3)
			if err != nil {
				return err
			}
			code = generated
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO qc_templates (tenant_id, code, name, stage_name)
			VALUES ($1,$2,$3,$4) RETURNING id`,
			tenantID, code, req.Name, nullIfEmpty(req.StageName)).Scan(&id); err != nil {
			return err
		}
		for i, item := range req.Items {
			if strings.TrimSpace(item.Label) == "" {
				return invalid("items", "REQUIRED", "Each checklist item needs a label.")
			}
			if item.ItemType == "" {
				item.ItemType = "pass_fail"
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO qc_template_items (tenant_id, template_id, label, item_type, required, sequence)
				VALUES ($1,$2,$3,$4,$5,$6)`,
				tenantID, id, item.Label, item.ItemType, item.Required, i); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "qc_template.created", EntityType: "qc_template", EntityID: &id,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A QC template with this code already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

// ---------------------------------------------------------------------------
// Inspections, defects and rework
// ---------------------------------------------------------------------------

type inspection struct {
	ID                string    `json:"id"`
	InspectionNumber  string    `json:"inspection_number"`
	WorkOrderID       *string   `json:"work_order_id,omitempty"`
	SalesOrderID      *string   `json:"sales_order_id,omitempty"`
	InspectionDate    string    `json:"inspection_date"`
	InspectedQuantity string    `json:"inspected_quantity"`
	PassedQuantity    string    `json:"passed_quantity"`
	FailedQuantity    string    `json:"failed_quantity"`
	Result            string    `json:"result"`
	Inspector         *string   `json:"inspector,omitempty"`
	Notes             *string   `json:"notes,omitempty"`
	AQLPlanID         *string   `json:"aql_plan_id,omitempty"`
	LotSize           *string   `json:"lot_size,omitempty"`
	SampleSize        *int      `json:"sample_size,omitempty"`
	AcceptNumber      *int      `json:"accept_number,omitempty"`
	RejectNumber      *int      `json:"reject_number,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

const inspectionSelect = `
	SELECT id, inspection_number, work_order_id, sales_order_id, inspection_date::text,
	       inspected_quantity::text, passed_quantity::text, failed_quantity::text,
	       result, inspector, notes, aql_plan_id, lot_size::text, sample_size,
	       accept_number, reject_number, created_at
	FROM qc_inspections`

func scanInspection(row rowScanner) (inspection, error) {
	var i inspection
	err := row.Scan(&i.ID, &i.InspectionNumber, &i.WorkOrderID, &i.SalesOrderID, &i.InspectionDate,
		&i.InspectedQuantity, &i.PassedQuantity, &i.FailedQuantity, &i.Result, &i.Inspector, &i.Notes,
		&i.AQLPlanID, &i.LotSize, &i.SampleSize, &i.AcceptNumber, &i.RejectNumber, &i.CreatedAt)
	return i, err
}

func (a *API) handleListInspections(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), inspectionSelect+`
		WHERE tenant_id=$1 ORDER BY inspection_date DESC, created_at DESC LIMIT 200`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []inspection{}
	for rows.Next() {
		i, err := scanInspection(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, i)
	}
	writeData(w, http.StatusOK, out, nil)
}

type inspectionRequest struct {
	TemplateID        string `json:"template_id"`
	WorkOrderID       string `json:"work_order_id"`
	SalesOrderID      string `json:"sales_order_id"`
	InspectionDate    string `json:"inspection_date"`
	InspectedQuantity string `json:"inspected_quantity"`
	PassedQuantity    string `json:"passed_quantity"`
	FailedQuantity    string `json:"failed_quantity"`
	Result            string `json:"result"`
	Inspector         string `json:"inspector"`
	Notes             string `json:"notes"`
	LotSize           string `json:"lot_size"`
	AQLPlanID         string `json:"aql_plan_id"`
}

func (a *API) handleCreateInspection(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.create") {
		return
	}
	var req inspectionRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	date, err := parseDate(req.InspectionDate, "inspection_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	inspected, err := parseDecimal(req.InspectedQuantity, "inspected_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	passed, err := parseDecimal(defaultString(req.PassedQuantity, "0"), "passed_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	failed, err := parseDecimal(defaultString(req.FailedQuantity, "0"), "failed_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if passed.Add(failed).GreaterThan(inspected) {
		a.fail(w, r, invalid("inspected_quantity", "INVALID", "Passed plus failed cannot exceed inspected quantity."))
		return
	}
	if req.Result == "" {
		req.Result = "pass"
		if failed.GreaterThan(decimal.Zero) {
			req.Result = "fail"
		}
	}
	switch req.Result {
	case "pass", "fail", "hold":
	default:
		a.fail(w, r, invalid("result", "INVALID", "Result must be pass, fail or hold."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var planID any
	var lotSizeArg any
	var sampleSizeArg, acceptArg, rejectArg any
	if strings.TrimSpace(req.LotSize) != "" {
		lotSize, err := parseDecimal(req.LotSize, "lot_size", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		lotSizeArg = lotSize.StringFixed(6)
		var resolvedID string
		var sample, accept, reject int
		if err := a.pool.QueryRow(r.Context(), `
			SELECT id::text, sample_size, accept_number, reject_number FROM aql_plans
			WHERE aql=2.5 AND $1::numeric >= lot_min AND $1::numeric <= lot_max
			ORDER BY lot_min LIMIT 1`, lotSize.String()).Scan(&resolvedID, &sample, &accept, &reject); err == nil {
			planID = resolvedID
			sampleSizeArg = sample
			acceptArg = accept
			rejectArg = reject
		}
	} else if strings.TrimSpace(req.AQLPlanID) != "" {
		if _, err := uuid.Parse(req.AQLPlanID); err != nil {
			a.fail(w, r, invalid("aql_plan_id", "INVALID", "Select a valid AQL plan."))
			return
		}
		planID = req.AQLPlanID
		_ = a.pool.QueryRow(r.Context(), `SELECT sample_size, accept_number, reject_number FROM aql_plans WHERE id=$1`,
			req.AQLPlanID).Scan(&sampleSizeArg, &acceptArg, &rejectArg)
	}
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "qc_inspection", "QCI-", 5)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO qc_inspections
				(tenant_id, inspection_number, template_id, work_order_id, sales_order_id, inspection_date,
				 inspected_quantity, passed_quantity, failed_quantity, result, inspector, notes,
				 aql_plan_id, lot_size, sample_size, accept_number, reject_number, created_by)
			VALUES ($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,$6,$7,$8,$9,$10,$11,$12,
			        NULLIF($13,'')::uuid,$14,$15,$16,$17,$18)
			RETURNING id`,
			tenantID, number, req.TemplateID, req.WorkOrderID, req.SalesOrderID, date,
			inspected.String(), passed.String(), failed.String(), req.Result,
			nullIfEmpty(req.Inspector), nullIfEmpty(req.Notes), planID, lotSizeArg,
			sampleSizeArg, acceptArg, rejectArg, p.User.ID).Scan(&id); err != nil {
			return err
		}
		event := "qc.passed"
		if req.Result != "pass" {
			event = "qc.failed"
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,$2,'qc_inspection',$3,$4)`,
			tenantID, event, id, map[string]any{"inspection_id": id, "result": req.Result}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "qc_inspection.created", EntityType: "qc_inspection", EntityID: &id,
			After: req, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	i, err := scanInspection(a.pool.QueryRow(r.Context(), inspectionSelect+` WHERE tenant_id=$1 AND id=$2`, tenantID, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, i, nil)
}

type defect struct {
	ID           string    `json:"id"`
	InspectionID *string   `json:"inspection_id,omitempty"`
	WorkOrderID  *string   `json:"work_order_id,omitempty"`
	Code         string    `json:"code"`
	Description  string    `json:"description"`
	Severity     string    `json:"severity"`
	Quantity     string    `json:"quantity"`
	Disposition  string    `json:"disposition"`
	Notes        *string   `json:"notes,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

func (a *API) handleListDefects(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, inspection_id, work_order_id, code, description, severity, quantity::text,
		       disposition, notes, created_at
		FROM defects WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 200`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []defect{}
	for rows.Next() {
		var d defect
		if err := rows.Scan(&d.ID, &d.InspectionID, &d.WorkOrderID, &d.Code, &d.Description,
			&d.Severity, &d.Quantity, &d.Disposition, &d.Notes, &d.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, d)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateDefect(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.create") {
		return
	}
	var req struct {
		InspectionID string `json:"inspection_id"`
		WorkOrderID  string `json:"work_order_id"`
		Code         string `json:"code"`
		Description  string `json:"description"`
		Severity     string `json:"severity"`
		Quantity     string `json:"quantity"`
		Disposition  string `json:"disposition"`
		Notes        string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Description = strings.TrimSpace(req.Description)
	if req.Description == "" || req.Code == "" {
		a.fail(w, r, invalid("description", "REQUIRED", "Defect code and description are required."))
		return
	}
	qty, err := parseDecimal(req.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Severity == "" {
		req.Severity = "minor"
	}
	if req.Disposition == "" {
		req.Disposition = "rework"
	}
	var id string
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO defects
			(tenant_id, inspection_id, work_order_id, code, description, severity, quantity, disposition, notes)
		VALUES ($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,$4,$5,$6,$7,$8,$9) RETURNING id`,
		p.ActiveTenant.ID, req.InspectionID, req.WorkOrderID, strings.ToUpper(req.Code), req.Description,
		req.Severity, qty.String(), req.Disposition, nullIfEmpty(req.Notes)).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

type reworkOrder struct {
	ID               string    `json:"id"`
	ReworkNumber     string    `json:"rework_number"`
	DefectID         *string   `json:"defect_id,omitempty"`
	WorkOrderID      *string   `json:"work_order_id,omitempty"`
	Quantity         string    `json:"quantity"`
	AssignedTo       *string   `json:"assigned_to,omitempty"`
	Status           string    `json:"status"`
	DueDate          *string   `json:"due_date,omitempty"`
	AcceptedQuantity string    `json:"accepted_quantity"`
	ScrapQuantity    string    `json:"scrap_quantity"`
	ReasonCode       *string   `json:"reason_code,omitempty"`
	ReasonName       *string   `json:"reason_name,omitempty"`
	CostPerUnit      string    `json:"cost_per_unit"`
	TotalCost        string    `json:"total_cost"`
	Notes            *string   `json:"notes,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

func (a *API) handleListRework(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT r.id, r.rework_number, r.defect_id, r.work_order_id, r.quantity::text, r.assigned_to, r.status,
		       r.due_date::text, r.accepted_quantity::text, r.scrap_quantity::text,
		       r.reason_code_id, c.name, r.cost_per_unit::text,
		       (r.quantity * r.cost_per_unit)::text, r.notes, r.created_at
		FROM rework_orders r
		LEFT JOIN rework_reason_codes c ON c.code=r.reason_code_id
		WHERE r.tenant_id=$1 ORDER BY r.created_at DESC LIMIT 200`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []reworkOrder{}
	for rows.Next() {
		var rw reworkOrder
		if err := rows.Scan(&rw.ID, &rw.ReworkNumber, &rw.DefectID, &rw.WorkOrderID, &rw.Quantity,
			&rw.AssignedTo, &rw.Status, &rw.DueDate, &rw.AcceptedQuantity, &rw.ScrapQuantity,
			&rw.ReasonCode, &rw.ReasonName, &rw.CostPerUnit, &rw.TotalCost, &rw.Notes, &rw.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		rw.TotalCost = decimal.RequireFromString(rw.TotalCost).StringFixed(2)
		out = append(out, rw)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateRework(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.create") {
		return
	}
	var req struct {
		DefectID    string `json:"defect_id"`
		WorkOrderID string `json:"work_order_id"`
		Quantity    string `json:"quantity"`
		AssignedTo  string `json:"assigned_to"`
		DueDate     string `json:"due_date"`
		Notes       string `json:"notes"`
		ReasonCode  string `json:"reason_code"`
		CostPerUnit string `json:"cost_per_unit"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	qty, err := parseDecimal(req.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	cost := decimal.Zero
	if strings.TrimSpace(req.CostPerUnit) != "" {
		parsed, err := parseDecimal(req.CostPerUnit, "cost_per_unit", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		cost = parsed
	}
	var due *time.Time
	if req.DueDate != "" {
		d, err := parseDate(req.DueDate, "due_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		due = &d
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "rework", "RW-", 5)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO rework_orders
				(tenant_id, rework_number, defect_id, work_order_id, quantity, assigned_to, due_date,
				 reason_code_id, cost_per_unit, notes)
			VALUES ($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,$5,NULLIF($6,'')::uuid,$7,
			        NULLIF($8,''),$9,$10)
			RETURNING id`,
			tenantID, number, req.DefectID, req.WorkOrderID, qty.String(), req.AssignedTo, due,
			req.ReasonCode, cost.StringFixed(4), nullIfEmpty(req.Notes)).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "rework.created", EntityType: "rework_order", EntityID: &id,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

func (a *API) handleReworkAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	action := r.PathValue("action")
	var current string
	if err := a.pool.QueryRow(r.Context(), `SELECT status FROM rework_orders WHERE tenant_id=$1 AND id=$2`,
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
	case "start":
		if current == "open" || current == "assigned" {
			next = "in_progress"
		}
	case "submit":
		if current == "in_progress" {
			next = "awaiting_inspection"
		}
	case "accept":
		if current == "awaiting_inspection" {
			next = "accepted"
		}
	case "close":
		if current == "accepted" {
			next = "closed"
		}
	case "cancel":
		if current != "closed" && current != "accepted" {
			next = "cancelled"
		}
	}
	if next == "" {
		a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Rework order cannot move to "+action+" from "+current+"."))
		return
	}
	_, err := a.pool.Exec(r.Context(), `
		UPDATE rework_orders SET status=$3, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id, next)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"status": next}, nil)
}

// ---------------------------------------------------------------------------
// Customer returns
// ---------------------------------------------------------------------------

type customerReturn struct {
	ID           string    `json:"id"`
	ReturnNumber string    `json:"return_number"`
	CustomerID   string    `json:"customer_id"`
	CustomerName string    `json:"customer_name"`
	SalesOrderID *string   `json:"sales_order_id,omitempty"`
	ReturnDate   string    `json:"return_date"`
	Reason       string    `json:"reason"`
	Status       string    `json:"status"`
	Notes        *string   `json:"notes,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

func (a *API) handleListReturns(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT r.id, r.return_number, r.customer_id, c.name, r.sales_order_id, r.return_date::text,
		       r.reason, r.status, r.notes, r.created_at
		FROM customer_returns r
		JOIN customers c ON c.tenant_id=r.tenant_id AND c.id=r.customer_id
		WHERE r.tenant_id=$1 ORDER BY r.created_at DESC LIMIT 200`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []customerReturn{}
	for rows.Next() {
		var ret customerReturn
		if err := rows.Scan(&ret.ID, &ret.ReturnNumber, &ret.CustomerID, &ret.CustomerName, &ret.SalesOrderID,
			&ret.ReturnDate, &ret.Reason, &ret.Status, &ret.Notes, &ret.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, ret)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateReturn(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.create") {
		return
	}
	var req struct {
		CustomerID   string `json:"customer_id"`
		SalesOrderID string `json:"sales_order_id"`
		ReturnDate   string `json:"return_date"`
		Reason       string `json:"reason"`
		Notes        string `json:"notes"`
		Lines        []struct {
			Description string `json:"description"`
			Quantity    string `json:"quantity"`
			Disposition string `json:"disposition"`
			LocationID  string `json:"location_id"`
		} `json:"lines"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.CustomerID); err != nil {
		a.fail(w, r, invalid("customer_id", "INVALID", "Select a valid customer."))
		return
	}
	date, err := parseDate(req.ReturnDate, "return_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if strings.TrimSpace(req.Reason) == "" || len(req.Lines) == 0 {
		a.fail(w, r, invalid("reason", "REQUIRED", "Return reason and at least one line are required."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "customer_return", "RET-", 5)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO customer_returns
				(tenant_id, return_number, customer_id, sales_order_id, return_date, reason, notes, created_by)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8) RETURNING id`,
			tenantID, number, req.CustomerID, req.SalesOrderID, date, req.Reason,
			nullIfEmpty(req.Notes), p.User.ID).Scan(&id); err != nil {
			return err
		}
		for _, line := range req.Lines {
			qty, err := parseDecimal(line.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
			if err != nil {
				return err
			}
			disposition := line.Disposition
			if disposition == "" {
				disposition = "restock"
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO customer_return_lines
					(tenant_id, return_id, description, quantity, disposition, location_id)
				VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid)`,
				tenantID, id, line.Description, qty.String(), disposition, line.LocationID); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "customer_return.created", EntityType: "customer_return", EntityID: &id,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

func (a *API) handleReturnAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	action := r.PathValue("action")
	var current string
	if err := a.pool.QueryRow(r.Context(), `SELECT status FROM customer_returns WHERE tenant_id=$1 AND id=$2`,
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
	case "receive":
		if current == "requested" {
			next = "received"
		}
	case "inspect":
		if current == "received" {
			next = "inspected"
		}
	case "approve":
		if current == "inspected" {
			next = "approved"
		}
	case "post":
		if current == "approved" {
			next = "posted"
		}
	case "reject":
		if current == "requested" || current == "received" || current == "inspected" {
			next = "rejected"
		}
	}
	if next == "" {
		a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Return cannot move to "+action+" from "+current+"."))
		return
	}
	_, err := a.pool.Exec(r.Context(), `
		UPDATE customer_returns SET status=$3, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id, next)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if next == "posted" {
		_, _ = a.pool.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'customer.return.posted','customer_return',$2,$3)`,
			p.ActiveTenant.ID, id, map[string]any{"return_id": id})
	}
	writeData(w, http.StatusOK, map[string]any{"status": next}, nil)
}
