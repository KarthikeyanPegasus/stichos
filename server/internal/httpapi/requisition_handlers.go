package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

type requisitionLine struct {
	ID                string  `json:"id"`
	MaterialID        string  `json:"material_id"`
	MaterialCode      string  `json:"material_code"`
	MaterialName      string  `json:"material_name"`
	Description       string  `json:"description"`
	Quantity          string  `json:"quantity"`
	UnitID            *string `json:"unit_id,omitempty"`
	EstimatedUnitRate string  `json:"estimated_unit_rate"`
	SortOrder         int     `json:"sort_order"`
}

type purchaseRequisition struct {
	ID                string            `json:"id"`
	RequisitionNumber string            `json:"requisition_number"`
	RequestedBy       *string           `json:"requested_by,omitempty"`
	Department        *string           `json:"department,omitempty"`
	RequiredDate      string            `json:"required_date"`
	Status            string            `json:"status"`
	Notes             *string           `json:"notes,omitempty"`
	PurchaseOrderID   *string           `json:"purchase_order_id,omitempty"`
	CreatedAt         time.Time         `json:"created_at"`
	Lines             []requisitionLine `json:"lines,omitempty"`
}

type requisitionLineInput struct {
	MaterialID        string `json:"material_id"`
	Description       string `json:"description"`
	Quantity          string `json:"quantity"`
	UnitID            string `json:"unit_id"`
	EstimatedUnitRate string `json:"estimated_unit_rate"`
}

func (a *API) handleListRequisitions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, requisition_number, requested_by, department, required_date::text, status, notes,
		       purchase_order_id, created_at
		FROM purchase_requisitions WHERE tenant_id=$1 ORDER BY created_at DESC`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []purchaseRequisition{}
	for rows.Next() {
		var req purchaseRequisition
		if err := rows.Scan(&req.ID, &req.RequisitionNumber, &req.RequestedBy, &req.Department,
			&req.RequiredDate, &req.Status, &req.Notes, &req.PurchaseOrderID, &req.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, req)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateRequisition(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.create") {
		return
	}
	var req struct {
		RequestedBy  string                 `json:"requested_by"`
		Department   string                 `json:"department"`
		RequiredDate string                 `json:"required_date"`
		Notes        string                 `json:"notes"`
		Lines        []requisitionLineInput `json:"lines"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	required, err := parseDate(req.RequiredDate, "required_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Lines) == 0 || len(req.Lines) > 100 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "A requisition needs between 1 and 100 lines."))
		return
	}
	tenantID := p.ActiveTenant.ID
	type computed struct {
		in          requisitionLineInput
		description string
		qty         decimal.Decimal
		rate        decimal.Decimal
		unitID      *string
	}
	var lines []computed
	for _, in := range req.Lines {
		if _, err := uuid.Parse(in.MaterialID); err != nil {
			a.fail(w, r, invalid("material_id", "INVALID", "Select a valid material."))
			return
		}
		qty, err := parseDecimal(in.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		rate := decimal.Zero
		if strings.TrimSpace(in.EstimatedUnitRate) != "" {
			rate, err = parseDecimal(in.EstimatedUnitRate, "estimated_unit_rate", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
			if err != nil {
				a.fail(w, r, err)
				return
			}
		}
		description := strings.TrimSpace(in.Description)
		if description == "" {
			var name string
			if err := a.pool.QueryRow(r.Context(), `SELECT name FROM materials WHERE tenant_id=$1 AND id=$2`,
				tenantID, in.MaterialID).Scan(&name); err != nil {
				a.fail(w, r, invalid("material_id", "NOT_FOUND", "Material was not found."))
				return
			}
			description = name
		}
		var unitID *string
		if _, err := uuid.Parse(in.UnitID); err == nil {
			unitID = &in.UnitID
		}
		lines = append(lines, computed{in: in, description: description, qty: qty, rate: rate, unitID: unitID})
	}
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "purchase_requisition", "REQ-", 5)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO purchase_requisitions
				(tenant_id, requisition_number, requested_by, department, required_date, notes, created_by)
			VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),$5,NULLIF($6,''),$7) RETURNING id`,
			tenantID, number, strings.TrimSpace(req.RequestedBy), strings.TrimSpace(req.Department),
			required, strings.TrimSpace(req.Notes), p.User.ID).Scan(&id); err != nil {
			return err
		}
		for i, line := range lines {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO purchase_requisition_lines
					(tenant_id, requisition_id, material_id, description, quantity, unit_id,
					 estimated_unit_rate, sort_order)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
				tenantID, id, line.in.MaterialID, line.description, line.qty.String(),
				line.unitID, line.rate.StringFixed(4), i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	detail, err := a.loadRequisition(r, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, detail, nil)
}

func (a *API) loadRequisition(r *http.Request, tenantID, id string) (purchaseRequisition, error) {
	var req purchaseRequisition
	err := a.pool.QueryRow(r.Context(), `
		SELECT id, requisition_number, requested_by, department, required_date::text, status, notes,
		       purchase_order_id, created_at
		FROM purchase_requisitions WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(
		&req.ID, &req.RequisitionNumber, &req.RequestedBy, &req.Department, &req.RequiredDate,
		&req.Status, &req.Notes, &req.PurchaseOrderID, &req.CreatedAt)
	if err != nil {
		return req, err
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.material_id, m.code, m.name, l.description, l.quantity::text, l.unit_id,
		       l.estimated_unit_rate::text, l.sort_order
		FROM purchase_requisition_lines l
		JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		WHERE l.tenant_id=$1 AND l.requisition_id=$2 ORDER BY l.sort_order`, tenantID, id)
	if err != nil {
		return req, err
	}
	defer rows.Close()
	req.Lines = []requisitionLine{}
	for rows.Next() {
		var line requisitionLine
		if err := rows.Scan(&line.ID, &line.MaterialID, &line.MaterialCode, &line.MaterialName,
			&line.Description, &line.Quantity, &line.UnitID, &line.EstimatedUnitRate, &line.SortOrder); err != nil {
			return req, err
		}
		req.Lines = append(req.Lines, line)
	}
	return req, rows.Err()
}

func (a *API) handleGetRequisition(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	req, err := a.loadRequisition(r, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, req, nil)
}

func (a *API) handleRequisitionAction(w http.ResponseWriter, r *http.Request, p identity.Principal, action string) {
	if !requireTenant(w, r, p) {
		return
	}
	permission := "procurement.edit"
	if action == "approve" || action == "reject" {
		permission = "procurement.approve"
	}
	if !requirePermission(w, r, p, permission) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var from, to string
	switch action {
	case "submit":
		from, to = "draft", "submitted"
	case "approve":
		from, to = "submitted", "approved"
	case "reject":
		from, to = "submitted", "rejected"
	case "cancel":
		from, to = "draft", "cancelled"
	default:
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE purchase_requisitions
		SET status=$4::varchar, approved_by=CASE WHEN $4::varchar='approved' THEN $5::uuid ELSE approved_by END,
		    approved_at=CASE WHEN $4::varchar='approved' THEN now() ELSE approved_at END, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 AND status=$3`, tenantID, id, from, to, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Requisition cannot be "+action+"ed from its current status."))
		return
	}
	detail, err := a.loadRequisition(r, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, detail, nil)
}

func (a *API) handleConvertRequisition(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.create") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		SupplierID   string `json:"supplier_id"`
		ExpectedDate string `json:"expected_date"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.SupplierID); err != nil {
		a.fail(w, r, invalid("supplier_id", "INVALID", "Select a valid supplier."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var supplierName string
	if err := a.pool.QueryRow(r.Context(), `SELECT name FROM suppliers WHERE tenant_id=$1 AND id=$2 AND status='active'`,
		tenantID, req.SupplierID).Scan(&supplierName); err != nil {
		a.fail(w, r, invalid("supplier_id", "NOT_FOUND", "Supplier was not found."))
		return
	}
	requisition, err := a.loadRequisition(r, tenantID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if requisition.Status != "approved" {
		a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Only approved requisitions can be converted."))
		return
	}
	orderDate := time.Now()
	expected := orderDate.AddDate(0, 0, 7)
	if req.ExpectedDate != "" {
		expected, err = parseDate(req.ExpectedDate, "expected_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if expected.Before(orderDate) {
		a.fail(w, r, invalid("expected_date", "DATE_ORDER", "Expected date must not precede today."))
		return
	}
	var poID, poNumber string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "purchase_order", "PO-", 5)
		if err != nil {
			return err
		}
		poNumber = number
		subtotal := decimal.Zero
		for _, line := range requisition.Lines {
			qty, _ := decimal.NewFromString(line.Quantity)
			rate, _ := decimal.NewFromString(line.EstimatedUnitRate)
			subtotal = subtotal.Add(qty.Mul(rate))
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO purchase_orders
				(tenant_id, po_number, supplier_id, order_date, expected_date, status, currency,
				 subtotal, tax_total, grand_total, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,'draft',$6,$7,0,$7,$8,$9) RETURNING id`,
			tenantID, number, req.SupplierID, orderDate, expected, p.ActiveTenant.Currency,
			subtotal.StringFixed(4), nullIfEmpty("Converted from "+requisition.RequisitionNumber), p.User.ID).Scan(&poID); err != nil {
			return err
		}
		for i, line := range requisition.Lines {
			qty, _ := decimal.NewFromString(line.Quantity)
			rate, _ := decimal.NewFromString(line.EstimatedUnitRate)
			lineTotal := qty.Mul(rate)
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO purchase_order_lines
					(tenant_id, purchase_order_id, material_id, description, quantity, received_quantity,
					 unit_id, unit_rate, tax_rate, line_subtotal, tax_amount, line_total, sort_order)
				VALUES ($1,$2,$3,$4,$5,0,$6,$7,0,$8,0,$8,$9)`,
				tenantID, poID, line.MaterialID, line.Description, qty.String(), line.UnitID,
				rate.StringFixed(4), lineTotal.StringFixed(4), i); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(r.Context(), `
			UPDATE purchase_requisitions
			SET status='converted', purchase_order_id=$3, updated_at=now()
			WHERE tenant_id=$1 AND id=$2 AND status='approved'`, tenantID, id, poID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return invalid("status", "INVALID_TRANSITION", "Requisition was already converted.")
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"purchase_order_id": poID, "po_number": poNumber,
		"supplier_name": supplierName, "status": "draft"}, nil)
}
