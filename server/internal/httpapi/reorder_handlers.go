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

type reorderSuggestion struct {
	MaterialID      string
	Code            string
	Name            string
	ReorderLevel    decimal.Decimal
	ReorderQuantity decimal.Decimal
	Available       decimal.Decimal
	OnOrder         decimal.Decimal
	SuggestedQty    decimal.Decimal
	SupplierID      string
	SupplierName    string
	LeadDays        int
	UnitCost        decimal.Decimal
	AutoReorder     bool
}

func (a *API) loadReorderSuggestions(ctx context.Context, tenantID string) ([]reorderSuggestion, error) {
	rows, err := a.pool.Query(ctx, `
		SELECT m.id::text, m.code, m.name, m.reorder_level::text, m.reorder_quantity::text,
		       COALESCE(SUM(b.on_hand_quantity - b.reserved_quantity),0)::text,
		       COALESCE((
		         SELECT SUM(pol.quantity - pol.received_quantity)
		         FROM purchase_order_lines pol
		         JOIN purchase_orders po ON po.tenant_id=pol.tenant_id AND po.id=pol.purchase_order_id
		         WHERE pol.tenant_id=m.tenant_id AND pol.material_id=m.id
		           AND po.status IN ('approved','sent','partially_received')
		       ),0)::text
		FROM materials m
		LEFT JOIN inventory_balances b ON b.tenant_id=m.tenant_id AND b.material_id=m.id
		WHERE m.tenant_id=$1 AND m.status='active' AND m.reorder_level > 0
		GROUP BY m.id, m.code, m.name, m.reorder_level, m.reorder_quantity, m.tenant_id
		ORDER BY m.name`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []reorderSuggestion{}
	for rows.Next() {
		var item reorderSuggestion
		var level, reorderQty, available, onOrder string
		if err := rows.Scan(&item.MaterialID, &item.Code, &item.Name, &level, &reorderQty,
			&available, &onOrder); err != nil {
			return nil, err
		}
		item.ReorderLevel = decimal.RequireFromString(level)
		item.ReorderQuantity = decimal.RequireFromString(reorderQty)
		item.Available = decimal.RequireFromString(available)
		item.OnOrder = decimal.RequireFromString(onOrder)
		effective := item.Available.Add(item.OnOrder)
		if !effective.LessThan(item.ReorderLevel) {
			continue
		}
		var open bool
		if err := a.pool.QueryRow(ctx, `
			SELECT EXISTS(
			  SELECT 1 FROM reorder_actions ra
			  JOIN purchase_orders po ON po.tenant_id=ra.tenant_id AND po.id=ra.purchase_order_id
			  WHERE ra.tenant_id=$1 AND ra.material_id=$2 AND ra.status='open'
			    AND po.status NOT IN ('received','closed','cancelled')
			)`, tenantID, item.MaterialID).Scan(&open); err != nil {
			return nil, err
		}
		if open {
			continue
		}
		shortage := item.ReorderLevel.Sub(effective)
		item.SuggestedQty = item.ReorderQuantity
		if shortage.GreaterThan(item.SuggestedQty) {
			item.SuggestedQty = shortage
		}
		if item.SuggestedQty.LessThanOrEqual(decimal.Zero) {
			continue
		}
		_ = a.pool.QueryRow(ctx, `
			SELECT ms.supplier_id::text, s.name, ms.lead_time_days, ms.last_unit_cost::text, ms.auto_reorder
			FROM material_suppliers ms JOIN suppliers s ON s.tenant_id=ms.tenant_id AND s.id=ms.supplier_id
			WHERE ms.tenant_id=$1 AND ms.material_id=$2 AND s.status='active'
			ORDER BY ms.is_preferred DESC, ms.updated_at DESC LIMIT 1`,
			tenantID, item.MaterialID).Scan(&item.SupplierID, &item.SupplierName,
			&item.LeadDays, &item.UnitCost, &item.AutoReorder)
		if item.SupplierID == "" {
			_ = a.pool.QueryRow(ctx, `
				SELECT po.supplier_id::text, s.name, pol.unit_rate::text
				FROM purchase_order_lines pol
				JOIN purchase_orders po ON po.tenant_id=pol.tenant_id AND po.id=pol.purchase_order_id
				JOIN suppliers s ON s.tenant_id=po.tenant_id AND s.id=po.supplier_id
				WHERE pol.tenant_id=$1 AND pol.material_id=$2
				ORDER BY po.order_date DESC LIMIT 1`,
				tenantID, item.MaterialID).Scan(&item.SupplierID, &item.SupplierName, &item.UnitCost)
			item.LeadDays = 7
			item.AutoReorder = true
		}
		if item.UnitCost.IsZero() {
			_ = a.pool.QueryRow(ctx, `SELECT standard_cost::text FROM materials WHERE tenant_id=$1 AND id=$2`,
				tenantID, item.MaterialID).Scan(&item.UnitCost)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (a *API) handleReorderSuggestions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	suggestions, err := a.loadReorderSuggestions(r.Context(), p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := []map[string]any{}
	for _, item := range suggestions {
		out = append(out, map[string]any{"material_id": item.MaterialID, "code": item.Code,
			"name": item.Name, "reorder_level": item.ReorderLevel.StringFixed(2),
			"reorder_quantity": item.ReorderQuantity.StringFixed(2),
			"available":        item.Available.StringFixed(2), "on_order": item.OnOrder.StringFixed(2),
			"suggested_quantity": item.SuggestedQty.StringFixed(2),
			"supplier_id":        item.SupplierID, "supplier_name": item.SupplierName,
			"lead_time_days": item.LeadDays, "unit_cost": item.UnitCost.StringFixed(2),
			"auto_reorder": item.AutoReorder})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleSaveMaterialSupplier(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.edit") {
		return
	}
	var req struct {
		MaterialID   string `json:"material_id"`
		SupplierID   string `json:"supplier_id"`
		LeadTimeDays int    `json:"lead_time_days"`
		LastUnitCost string `json:"last_unit_cost"`
		AutoReorder  bool   `json:"auto_reorder"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.MaterialID); err != nil {
		a.fail(w, r, invalid("material_id", "INVALID", "Select a valid material."))
		return
	}
	if _, err := uuid.Parse(req.SupplierID); err != nil {
		a.fail(w, r, invalid("supplier_id", "INVALID", "Select a valid supplier."))
		return
	}
	if req.LeadTimeDays < 0 || req.LeadTimeDays > 365 {
		a.fail(w, r, invalid("lead_time_days", "OUT_OF_RANGE", "Lead time must be between 0 and 365 days."))
		return
	}
	cost := decimal.Zero
	if strings.TrimSpace(req.LastUnitCost) != "" {
		parsed, err := parseDecimal(req.LastUnitCost, "last_unit_cost", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		cost = parsed
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE material_suppliers SET is_preferred=false
			WHERE tenant_id=$1 AND material_id=$2`, tenantID, req.MaterialID); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `
			INSERT INTO material_suppliers (tenant_id, material_id, supplier_id, is_preferred,
			  auto_reorder, lead_time_days, last_unit_cost)
			VALUES ($1,$2,$3,true,$4,$5,$6)
			ON CONFLICT (tenant_id, material_id, supplier_id) DO UPDATE
			SET is_preferred=true, auto_reorder=EXCLUDED.auto_reorder,
			    lead_time_days=EXCLUDED.lead_time_days, last_unit_cost=EXCLUDED.last_unit_cost,
			    updated_at=now()`, tenantID, req.MaterialID, req.SupplierID, req.AutoReorder,
			req.LeadTimeDays, cost.StringFixed(4))
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "saved"}, nil)
}

func (a *API) handleGenerateReorderPOs(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.create") {
		return
	}
	tenantID := p.ActiveTenant.ID
	suggestions, err := a.loadReorderSuggestions(r.Context(), tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	type group struct {
		supplierID   string
		supplierName string
		leadDays     int
		items        []reorderSuggestion
	}
	groups := map[string]*group{}
	unmapped := 0
	for _, item := range suggestions {
		if item.SupplierID == "" || !item.AutoReorder {
			unmapped++
			continue
		}
		g := groups[item.SupplierID]
		if g == nil {
			g = &group{supplierID: item.SupplierID, supplierName: item.SupplierName, leadDays: item.LeadDays}
			groups[item.SupplierID] = g
		}
		if item.LeadDays > g.leadDays {
			g.leadDays = item.LeadDays
		}
		g.items = append(g.items, item)
	}
	type createdOrder struct {
		ID     string
		Number string
		Items  int
	}
	created := []createdOrder{}
	today := time.Now()
	for _, g := range groups {
		var orderID string
		err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
			number, err := numbering.Next(r.Context(), tx, tenantID, "purchase_order", "PO-", 5)
			if err != nil {
				return err
			}
			expected := today.AddDate(0, 0, g.leadDays)
			if g.leadDays == 0 {
				expected = today.AddDate(0, 0, 7)
			}
			subtotal := decimal.Zero
			for _, item := range g.items {
				subtotal = subtotal.Add(item.SuggestedQty.Mul(item.UnitCost))
			}
			if err := tx.QueryRow(r.Context(), `
				INSERT INTO purchase_orders
					(tenant_id, po_number, supplier_id, order_date, expected_date, status,
					 currency, subtotal, tax_total, grand_total, notes, created_by)
				VALUES ($1,$2,$3,$4,$5,'draft',$6,$7,0,$7,$8,$9) RETURNING id`,
				tenantID, number, g.supplierID, today.Format("2006-01-02"), expected.Format("2006-01-02"),
				p.ActiveTenant.Currency, subtotal.StringFixed(4),
				"Auto-generated from reorder suggestions", p.User.ID).Scan(&orderID); err != nil {
				return err
			}
			for index, item := range g.items {
				lineTotal := item.SuggestedQty.Mul(item.UnitCost)
				if _, err := tx.Exec(r.Context(), `
					INSERT INTO purchase_order_lines
						(tenant_id, purchase_order_id, material_id, description, quantity, unit_rate,
						 tax_rate, line_subtotal, tax_amount, line_total, sort_order)
					VALUES ($1,$2,$3,$4,$5,$6,0,$7,0,$7,$8)`,
					tenantID, orderID, item.MaterialID, item.Name, item.SuggestedQty.String(),
					item.UnitCost.StringFixed(4), lineTotal.StringFixed(4), index); err != nil {
					return err
				}
				if _, err := tx.Exec(r.Context(), `
					INSERT INTO reorder_actions (tenant_id, material_id, purchase_order_id)
					VALUES ($1,$2,$3)`, tenantID, item.MaterialID, orderID); err != nil {
					return err
				}
			}
			created = append(created, createdOrder{ID: orderID, Number: number, Items: len(g.items)})
			return audit.Record(r.Context(), tx, audit.Entry{
				TenantID: &tenantID, ActorUserID: &p.User.ID,
				Action: "procurement.reorder_generated", EntityType: "purchase_order", EntityID: &orderID,
				After:         map[string]any{"items": len(g.items), "supplier_id": g.supplierID},
				CorrelationID: correlationID(r.Context()),
			})
		})
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	orders := []map[string]any{}
	for _, order := range created {
		orders = append(orders, map[string]any{"id": order.ID, "po_number": order.Number, "items": order.Items})
	}
	writeData(w, http.StatusCreated, map[string]any{"orders": orders, "orders_created": len(orders),
		"materials_ordered": len(suggestions) - unmapped, "unmapped": unmapped}, nil)
}

func (a *API) handleListMaterialSuppliers(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	materialID := strings.TrimSpace(r.URL.Query().Get("material_id"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT ms.material_id, m.name, ms.supplier_id, s.name, ms.is_preferred,
		       ms.auto_reorder, ms.lead_time_days, ms.last_unit_cost::text
		FROM material_suppliers ms
		JOIN materials m ON m.tenant_id=ms.tenant_id AND m.id=ms.material_id
		JOIN suppliers s ON s.tenant_id=ms.tenant_id AND s.id=ms.supplier_id
		WHERE ms.tenant_id=$1 AND (NULLIF($2,'')::uuid IS NULL OR ms.material_id=NULLIF($2,'')::uuid)
		ORDER BY ms.is_preferred DESC, m.name`, p.ActiveTenant.ID, materialID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var materialID, materialName, supplierID, supplierName, cost string
		var preferred, auto bool
		var lead int
		if err := rows.Scan(&materialID, &materialName, &supplierID, &supplierName, &preferred,
			&auto, &lead, &cost); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"material_id": materialID, "material_name": materialName,
			"supplier_id": supplierID, "supplier_name": supplierName, "is_preferred": preferred,
			"auto_reorder": auto, "lead_time_days": lead, "last_unit_cost": cost})
	}
	writeData(w, http.StatusOK, out, nil)
}
