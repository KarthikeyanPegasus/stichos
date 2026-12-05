package httpapi

import (
	"net/http"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListReworkReasonCodes(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT code, name, category, active FROM rework_reason_codes WHERE active ORDER BY category, name`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var code, name, category string
		var active bool
		if err := rows.Scan(&code, &name, &category, &active); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"code": code, "name": name, "category": category, "active": active})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleReworkAnalytics(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var orders, quantity, accepted, scrap, cost string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT count(*), COALESCE(sum(r.quantity),0)::text, COALESCE(sum(r.accepted_quantity),0)::text,
		       COALESCE(sum(r.scrap_quantity),0)::text,
		       COALESCE(sum(r.quantity * r.cost_per_unit),0)::text
		FROM rework_orders r
		WHERE r.tenant_id=$1 AND r.created_at::date BETWEEN $2 AND $3`,
		p.ActiveTenant.ID, rg.From, rg.To).
		Scan(&orders, &quantity, &accepted, &scrap, &cost); err != nil {
		a.fail(w, r, err)
		return
	}
	reasonRows, err := a.pool.Query(r.Context(), `
		SELECT COALESCE(r.reason_code_id,'UNCLASSIFIED'), COALESCE(c.name,'Unclassified'),
		       COALESCE(c.category,'unclassified'), count(r.id),
		       COALESCE(sum(r.quantity),0)::text, COALESCE(sum(r.quantity * r.cost_per_unit),0)::text
		FROM rework_orders r
		LEFT JOIN rework_reason_codes c ON c.code=r.reason_code_id
		WHERE r.tenant_id=$1 AND r.created_at::date BETWEEN $2 AND $3
		GROUP BY 1,2,3 ORDER BY sum(r.quantity * r.cost_per_unit) DESC`,
		p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	reasons := []map[string]any{}
	for reasonRows.Next() {
		var code, name, category, qty, reasonCost string
		var count int
		if err := reasonRows.Scan(&code, &name, &category, &count, &qty, &reasonCost); err != nil {
			reasonRows.Close()
			a.fail(w, r, err)
			return
		}
		reasons = append(reasons, map[string]any{"reason_code": code, "name": name,
			"category": category, "orders": count, "quantity": qty, "cost": reasonCost})
	}
	reasonRows.Close()
	defectRows, err := a.pool.Query(r.Context(), `
		SELECT d.code, d.description, count(r.id), COALESCE(sum(r.quantity),0)::text,
		       COALESCE(sum(r.quantity * r.cost_per_unit),0)::text
		FROM rework_orders r
		JOIN defects d ON d.tenant_id=r.tenant_id AND d.id=r.defect_id
		WHERE r.tenant_id=$1 AND r.created_at::date BETWEEN $2 AND $3
		GROUP BY d.code, d.description ORDER BY sum(r.quantity * r.cost_per_unit) DESC`,
		p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defects := []map[string]any{}
	for defectRows.Next() {
		var code, description, qty, defectCost string
		var count int
		if err := defectRows.Scan(&code, &description, &count, &qty, &defectCost); err != nil {
			defectRows.Close()
			a.fail(w, r, err)
			return
		}
		defects = append(defects, map[string]any{"defect_code": code, "description": description,
			"orders": count, "quantity": qty, "cost": defectCost})
	}
	defectRows.Close()
	monthlyRows, err := a.pool.Query(r.Context(), `
		SELECT to_char(r.created_at,'YYYY-MM'), count(*), COALESCE(sum(r.quantity),0)::text,
		       COALESCE(sum(r.quantity * r.cost_per_unit),0)::text
		FROM rework_orders r
		WHERE r.tenant_id=$1 AND r.created_at::date BETWEEN $2 AND $3
		GROUP BY 1 ORDER BY 1`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	monthly := []map[string]any{}
	for monthlyRows.Next() {
		var month, qty, monthCost string
		var count int
		if err := monthlyRows.Scan(&month, &count, &qty, &monthCost); err != nil {
			monthlyRows.Close()
			a.fail(w, r, err)
			return
		}
		monthly = append(monthly, map[string]any{"month": month, "orders": count,
			"quantity": qty, "cost": monthCost})
	}
	monthlyRows.Close()
	unitCost := decimal.Zero
	if qty, _ := decimal.NewFromString(quantity); qty.GreaterThan(decimal.Zero) {
		unitCost = decimal.RequireFromString(cost).Div(qty)
	}
	writeData(w, http.StatusOK, map[string]any{"from": rg.From, "to": rg.To,
		"orders": orders, "quantity": quantity, "accepted_quantity": accepted,
		"scrap_quantity": scrap, "total_cost": decimal.RequireFromString(cost).StringFixed(2),
		"cost_per_unit": unitCost.StringFixed(2), "by_reason": reasons,
		"by_defect": defects, "monthly": monthly}, nil)
}

var _ = strings.TrimSpace
