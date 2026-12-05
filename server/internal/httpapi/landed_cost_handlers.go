package httpapi

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

type landedCostLine struct {
	GRNLineID  string
	MaterialID string
	Material   string
	Basis      decimal.Decimal
	Allocated  decimal.Decimal
}

func (a *API) handleListLandedCosts(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	grnID := r.PathValue("id")
	if _, err := uuid.Parse(grnID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT e.id, e.entry_date::text, e.cost_type, e.amount::text, e.allocation_method,
		       COALESCE(e.reference,''), COALESCE(e.notes,''), e.created_at
		FROM landed_cost_entries e
		WHERE e.tenant_id=$1 AND e.goods_receipt_id=$2 ORDER BY e.entry_date DESC, e.created_at DESC`,
		p.ActiveTenant.ID, grnID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	type entry struct {
		ID, Date, CostType, Amount, Method, Reference, Notes string
		CreatedAt                                            time.Time
	}
	entries := []entry{}
	for rows.Next() {
		var item entry
		if err := rows.Scan(&item.ID, &item.Date, &item.CostType, &item.Amount, &item.Method,
			&item.Reference, &item.Notes, &item.CreatedAt); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		entries = append(entries, item)
	}
	rows.Close()
	out := []map[string]any{}
	for _, item := range entries {
		allocRows, err := a.pool.Query(r.Context(), `
			SELECT al.goods_receipt_line_id, al.material_id, m.name, al.basis::text, al.allocated_cost::text
			FROM landed_cost_allocations al
			JOIN materials m ON m.tenant_id=al.tenant_id AND m.id=al.material_id
			WHERE al.tenant_id=$1 AND al.entry_id=$2 ORDER BY m.name`, p.ActiveTenant.ID, item.ID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		allocations := []map[string]any{}
		for allocRows.Next() {
			var lineID, materialID, name, basis, cost string
			if err := allocRows.Scan(&lineID, &materialID, &name, &basis, &cost); err != nil {
				allocRows.Close()
				a.fail(w, r, err)
				return
			}
			allocations = append(allocations, map[string]any{"goods_receipt_line_id": lineID,
				"material_id": materialID, "material_name": name, "basis": basis, "allocated_cost": cost})
		}
		allocRows.Close()
		out = append(out, map[string]any{"id": item.ID, "entry_date": item.Date,
			"cost_type": item.CostType, "amount": item.Amount, "allocation_method": item.Method,
			"reference": item.Reference, "notes": item.Notes, "created_at": item.CreatedAt,
			"allocations": allocations})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateLandedCost(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.edit") {
		return
	}
	grnID := r.PathValue("id")
	if _, err := uuid.Parse(grnID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		EntryDate        string `json:"entry_date"`
		CostType         string `json:"cost_type"`
		Amount           string `json:"amount"`
		AllocationMethod string `json:"allocation_method"`
		Reference        string `json:"reference"`
		Notes            string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	date, err := parseDate(req.EntryDate, "entry_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	switch req.CostType {
	case "freight", "duty", "insurance", "handling", "other":
	default:
		a.fail(w, r, invalid("cost_type", "INVALID", "Cost type is not supported."))
		return
	}
	if req.AllocationMethod != "value" && req.AllocationMethod != "quantity" {
		a.fail(w, r, invalid("allocation_method", "INVALID", "Allocation method must be value or quantity."))
		return
	}
	amount, err := parseDecimal(req.Amount, "amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id::text, l.material_id::text, m.name, l.received_quantity::text, l.unit_cost::text
		FROM goods_receipt_lines l
		JOIN goods_receipts gr ON gr.tenant_id=l.tenant_id AND gr.id=l.goods_receipt_id
		JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		WHERE l.tenant_id=$1 AND l.goods_receipt_id=$2 ORDER BY m.name`, tenantID, grnID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	lines := []landedCostLine{}
	basisTotal := decimal.Zero
	for rows.Next() {
		var line landedCostLine
		var qty, cost string
		if err := rows.Scan(&line.GRNLineID, &line.MaterialID, &line.Material, &qty, &cost); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		qtyValue := decimal.RequireFromString(qty)
		costValue := decimal.RequireFromString(cost)
		line.Basis = qtyValue
		if req.AllocationMethod == "value" {
			line.Basis = qtyValue.Mul(costValue)
		}
		basisTotal = basisTotal.Add(line.Basis)
		lines = append(lines, line)
	}
	rows.Close()
	if len(lines) == 0 {
		a.fail(w, r, invalid("lines", "NOT_FOUND", "The goods receipt has no lines to allocate against."))
		return
	}
	if basisTotal.LessThanOrEqual(decimal.Zero) {
		a.fail(w, r, invalid("allocation_method", "INVALID", "Allocation basis is zero."))
		return
	}
	remaining := amount
	for index := range lines {
		if index == len(lines)-1 {
			lines[index].Allocated = remaining
			break
		}
		allocated := amount.Mul(lines[index].Basis).Div(basisTotal).Round(4)
		lines[index].Allocated = allocated
		remaining = remaining.Sub(allocated)
	}
	var entryID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO landed_cost_entries (tenant_id, goods_receipt_id, entry_date, cost_type,
			  amount, allocation_method, reference, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),NULLIF($8,''),$9) RETURNING id`,
			tenantID, grnID, date.Format("2006-01-02"), req.CostType, amount.StringFixed(4),
			req.AllocationMethod, nullIfEmpty(req.Reference), nullIfEmpty(req.Notes), p.User.ID).Scan(&entryID); err != nil {
			return err
		}
		for _, line := range lines {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO landed_cost_allocations (tenant_id, entry_id, goods_receipt_line_id,
				  material_id, basis, allocated_cost)
				VALUES ($1,$2,$3,$4,$5,$6)`, tenantID, entryID, line.GRNLineID, line.MaterialID,
				line.Basis.StringFixed(4), line.Allocated.StringFixed(4)); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "procurement.landed_cost_added", EntityType: "goods_receipt", EntityID: &grnID,
			After: map[string]any{"entry_id": entryID, "type": req.CostType,
				"amount": amount.StringFixed(2), "method": req.AllocationMethod},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": entryID, "amount": amount.StringFixed(2)}, nil)
}

func (a *API) handleDeleteLandedCost(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM landed_cost_entries WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id)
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

func (a *API) handleLandedCostReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT m.id, m.code, m.name,
		       COALESCE(sum(al.basis),0)::text, COALESCE(sum(al.allocated_cost),0)::text,
		       count(DISTINCT e.id)
		FROM landed_cost_allocations al
		JOIN landed_cost_entries e ON e.tenant_id=al.tenant_id AND e.id=al.entry_id
		JOIN materials m ON m.tenant_id=al.tenant_id AND m.id=al.material_id
		WHERE al.tenant_id=$1 AND e.entry_date BETWEEN $2 AND $3
		GROUP BY m.id, m.code, m.name ORDER BY sum(al.allocated_cost) DESC`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	total := decimal.Zero
	for rows.Next() {
		var id, code, name, basis, cost string
		var entries int
		if err := rows.Scan(&id, &code, &name, &basis, &cost, &entries); err != nil {
			a.fail(w, r, err)
			return
		}
		landed := decimal.RequireFromString(cost)
		total = total.Add(landed)
		out = append(out, map[string]any{"material_id": id, "code": code, "name": name,
			"basis": basis, "landed_cost": landed.StringFixed(2), "entries": entries})
	}
	writeData(w, http.StatusOK, map[string]any{"from": rg.From, "to": rg.To,
		"materials": out, "total_landed_cost": total.StringFixed(2)}, nil)
}
