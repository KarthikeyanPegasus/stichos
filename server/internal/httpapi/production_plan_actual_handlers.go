package httpapi

import (
	"net/http"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleProductionPlanActual(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	group := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("group_by")))
	if group != "stage" && group != "product" && group != "machine" && group != "worker" {
		group = "stage"
	}
	var query string
	switch group {
	case "product":
		query = `
			WITH planned AS (
			  SELECT COALESCE(wo.product_id::text,'') AS id, COALESCE(pr.name,'Unassigned') AS label,
			         sum(wo.target_quantity)::text AS planned
			  FROM work_orders wo
			  LEFT JOIN products pr ON pr.tenant_id=wo.tenant_id AND pr.id=wo.product_id
			  WHERE wo.tenant_id=$1 AND wo.status NOT IN ('draft','cancelled')
			    AND COALESCE(wo.planned_start, wo.created_at::date) <= $3::date
			    AND COALESCE(wo.planned_end, wo.created_at::date) >= $2::date
			  GROUP BY 1,2
			), actual AS (
			  SELECT COALESCE(wo.product_id::text,'') AS id, COALESCE(pr.name,'Unassigned') AS label,
			         sum(pe.good_quantity)::text AS actual,
			         sum(pe.reject_quantity)::text AS reject,
			         sum(pe.rework_quantity)::text AS rework,
			         sum(pe.hours_worked)::text AS hours,
			         count(pe.id) AS entries
			  FROM production_entries pe
			  JOIN work_orders wo ON wo.tenant_id=pe.tenant_id AND wo.id=pe.work_order_id
			  LEFT JOIN products pr ON pr.tenant_id=wo.tenant_id AND pr.id=wo.product_id
			  WHERE pe.tenant_id=$1 AND pe.status='posted' AND pe.production_date BETWEEN $2 AND $3
			  GROUP BY 1,2
			)
			SELECT COALESCE(p.id,a.id,''), COALESCE(p.label,a.label,'Unassigned'),
			       COALESCE(p.planned,'0')::text, COALESCE(a.actual,'0')::text,
			       COALESCE(a.reject,'0')::text, COALESCE(a.rework,'0')::text,
			       COALESCE(a.hours,'0')::text, COALESCE(a.entries,0)
			FROM planned p FULL OUTER JOIN actual a ON a.id=p.id
			ORDER BY 2`
	case "worker":
		query = `
			WITH planned AS (
			  SELECT COALESCE(ws.assigned_worker_id::text,'') AS id, COALESCE(wk.name,'Unassigned') AS label,
			         sum(ws.planned_quantity)::text AS planned
			  FROM work_order_stages ws
			  JOIN work_orders wo ON wo.tenant_id=ws.tenant_id AND wo.id=ws.work_order_id
			  LEFT JOIN workers wk ON wk.tenant_id=ws.tenant_id AND wk.id=ws.assigned_worker_id
			  WHERE ws.tenant_id=$1 AND wo.status NOT IN ('draft','cancelled')
			    AND COALESCE(ws.planned_start, wo.planned_start, wo.created_at::date) <= $3::date
			    AND COALESCE(ws.planned_end, wo.planned_end, wo.created_at::date) >= $2::date
			  GROUP BY 1,2
			), actual AS (
			  SELECT COALESCE(pe.worker_id::text,'') AS id, COALESCE(wk.name,'Unassigned') AS label,
			         sum(pe.good_quantity)::text AS actual,
			         sum(pe.reject_quantity)::text AS reject,
			         sum(pe.rework_quantity)::text AS rework,
			         sum(pe.hours_worked)::text AS hours,
			         count(pe.id) AS entries
			  FROM production_entries pe
			  LEFT JOIN workers wk ON wk.tenant_id=pe.tenant_id AND wk.id=pe.worker_id
			  WHERE pe.tenant_id=$1 AND pe.status='posted' AND pe.production_date BETWEEN $2 AND $3
			  GROUP BY 1,2
			)
			SELECT COALESCE(p.id,a.id,''), COALESCE(p.label,a.label,'Unassigned'),
			       COALESCE(p.planned,'0')::text, COALESCE(a.actual,'0')::text,
			       COALESCE(a.reject,'0')::text, COALESCE(a.rework,'0')::text,
			       COALESCE(a.hours,'0')::text, COALESCE(a.entries,0)
			FROM planned p FULL OUTER JOIN actual a ON a.id=p.id
			ORDER BY 2`
	case "machine":
		query = `
			WITH stage_machines AS (
			  SELECT pe.work_order_stage_id AS stage_id, pe.machine_id
			  FROM production_entries pe
			  WHERE pe.tenant_id=$1 AND pe.status='posted' AND pe.machine_id IS NOT NULL
			  GROUP BY 1,2
			), stage_counts AS (
			  SELECT stage_id, count(*) AS machine_count FROM stage_machines GROUP BY stage_id
			), machine_stage AS (
			  SELECT ws.id AS stage_id, ws.planned_quantity, sm.machine_id, sc.machine_count
			  FROM work_order_stages ws
			  JOIN work_orders wo ON wo.tenant_id=ws.tenant_id AND wo.id=ws.work_order_id
			  JOIN stage_machines sm ON sm.stage_id=ws.id
			  JOIN stage_counts sc ON sc.stage_id=ws.id
			  WHERE ws.tenant_id=$1 AND wo.status NOT IN ('draft','cancelled')
			    AND COALESCE(ws.planned_start, wo.planned_start, wo.created_at::date) <= $3::date
			    AND COALESCE(ws.planned_end, wo.planned_end, wo.created_at::date) >= $2::date
			), planned AS (
			  SELECT machine_id::text AS id, COALESCE(m.name,'Unassigned') AS label,
			         sum(planned_quantity / NULLIF(machine_count,0))::text AS planned
			  FROM machine_stage JOIN machines m ON m.tenant_id=$1 AND m.id=machine_stage.machine_id
			  GROUP BY 1,2
			), actual AS (
			  SELECT COALESCE(pe.machine_id::text,'') AS id, COALESCE(m.name,'Unassigned') AS label,
			         sum(pe.good_quantity)::text AS actual,
			         sum(pe.reject_quantity)::text AS reject,
			         sum(pe.rework_quantity)::text AS rework,
			         sum(pe.hours_worked)::text AS hours,
			         count(pe.id) AS entries
			  FROM production_entries pe
			  LEFT JOIN machines m ON m.tenant_id=pe.tenant_id AND m.id=pe.machine_id
			  WHERE pe.tenant_id=$1 AND pe.status='posted' AND pe.production_date BETWEEN $2 AND $3
			  GROUP BY 1,2
			)
			SELECT COALESCE(p.id,a.id,''), COALESCE(p.label,a.label,'Unassigned'),
			       COALESCE(p.planned,'0')::text, COALESCE(a.actual,'0')::text,
			       COALESCE(a.reject,'0')::text, COALESCE(a.rework,'0')::text,
			       COALESCE(a.hours,'0')::text, COALESCE(a.entries,0)
			FROM planned p FULL OUTER JOIN actual a ON a.id=p.id
			ORDER BY 2`
	default:
		group = "stage"
		query = `
			WITH planned AS (
			  SELECT ws.id::text AS id, ws.name AS label, sum(ws.planned_quantity)::text AS planned
			  FROM work_order_stages ws
			  JOIN work_orders wo ON wo.tenant_id=ws.tenant_id AND wo.id=ws.work_order_id
			  WHERE ws.tenant_id=$1 AND wo.status NOT IN ('draft','cancelled')
			    AND COALESCE(ws.planned_start, wo.planned_start, wo.created_at::date) <= $3::date
			    AND COALESCE(ws.planned_end, wo.planned_end, wo.created_at::date) >= $2::date
			  GROUP BY 1,2
			), actual AS (
			  SELECT COALESCE(pe.work_order_stage_id::text,'') AS id, COALESCE(ws.name,'Unassigned') AS label,
			         sum(pe.good_quantity)::text AS actual,
			         sum(pe.reject_quantity)::text AS reject,
			         sum(pe.rework_quantity)::text AS rework,
			         sum(pe.hours_worked)::text AS hours,
			         count(pe.id) AS entries
			  FROM production_entries pe
			  LEFT JOIN work_order_stages ws ON ws.tenant_id=pe.tenant_id AND ws.id=pe.work_order_stage_id
			  WHERE pe.tenant_id=$1 AND pe.status='posted' AND pe.production_date BETWEEN $2 AND $3
			  GROUP BY 1,2
			)
			SELECT COALESCE(p.id,a.id,''), COALESCE(p.label,a.label,'Unassigned'),
			       COALESCE(p.planned,'0')::text, COALESCE(a.actual,'0')::text,
			       COALESCE(a.reject,'0')::text, COALESCE(a.rework,'0')::text,
			       COALESCE(a.hours,'0')::text, COALESCE(a.entries,0)
			FROM planned p FULL OUTER JOIN actual a ON a.id=p.id
			ORDER BY 2`
	}
	rows, err := a.pool.Query(r.Context(), query, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	type metric struct {
		ID      string
		Label   string
		Planned decimal.Decimal
		Actual  decimal.Decimal
		Reject  decimal.Decimal
		Rework  decimal.Decimal
		Hours   decimal.Decimal
		Entries int
	}
	metrics := []metric{}
	totalPlanned := decimal.Zero
	totalActual := decimal.Zero
	for rows.Next() {
		var item metric
		var planned, actual, reject, rework, hours string
		if err := rows.Scan(&item.ID, &item.Label, &planned, &actual, &reject, &rework, &hours, &item.Entries); err != nil {
			a.fail(w, r, err)
			return
		}
		item.Planned = decimal.RequireFromString(planned)
		item.Actual = decimal.RequireFromString(actual)
		item.Reject = decimal.RequireFromString(reject)
		item.Rework = decimal.RequireFromString(rework)
		item.Hours = decimal.RequireFromString(hours)
		totalPlanned = totalPlanned.Add(item.Planned)
		totalActual = totalActual.Add(item.Actual)
		metrics = append(metrics, item)
	}
	out := []map[string]any{}
	for _, item := range metrics {
		attainment := decimal.Zero
		if item.Planned.GreaterThan(decimal.Zero) {
			attainment = item.Actual.Div(item.Planned).Mul(decimal.NewFromInt(100))
		}
		out = append(out, map[string]any{"id": item.ID, "label": item.Label,
			"planned": item.Planned.StringFixed(2), "actual": item.Actual.StringFixed(2),
			"variance":           item.Actual.Sub(item.Planned).StringFixed(2),
			"attainment_percent": attainment.StringFixed(2),
			"reject":             item.Reject.StringFixed(2), "rework": item.Rework.StringFixed(2),
			"hours": item.Hours.StringFixed(2), "entries": item.Entries})
	}
	totalAttainment := decimal.Zero
	if totalPlanned.GreaterThan(decimal.Zero) {
		totalAttainment = totalActual.Div(totalPlanned).Mul(decimal.NewFromInt(100))
	}
	writeData(w, http.StatusOK, map[string]any{"from": rg.From, "to": rg.To, "group_by": group,
		"rows": out, "total_planned": totalPlanned.StringFixed(2),
		"total_actual":       totalActual.StringFixed(2),
		"total_variance":     totalActual.Sub(totalPlanned).StringFixed(2),
		"attainment_percent": totalAttainment.StringFixed(2)}, nil)
}
