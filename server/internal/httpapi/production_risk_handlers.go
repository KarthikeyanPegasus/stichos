package httpapi

import (
	"net/http"

	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleProductionRisk(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	tenantID := p.ActiveTenant.ID
	orderRows, err := a.pool.Query(r.Context(), `
		SELECT wo.id, wo.work_order_number, wo.description, wo.status, wo.planned_start::text,
		       wo.planned_end::text, wo.target_quantity::text, wo.completed_quantity::text,
		       (wo.planned_end - CURRENT_DATE) AS days_left,
		       COALESCE(c.name,'')
		FROM work_orders wo
		LEFT JOIN sales_orders o ON o.tenant_id=wo.tenant_id AND o.id=wo.sales_order_id
		LEFT JOIN customers c ON c.tenant_id=o.tenant_id AND c.id=o.customer_id
		WHERE wo.tenant_id=$1 AND wo.status NOT IN ('completed','closed','cancelled')
		  AND wo.planned_end <= CURRENT_DATE + 14
		ORDER BY wo.planned_end`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	orders := []map[string]any{}
	overdue := 0
	atRisk := 0
	for orderRows.Next() {
		var id, number, description, status, plannedStart, plannedEnd, target, completed, customer string
		var daysLeft int
		if err := orderRows.Scan(&id, &number, &description, &status, &plannedStart, &plannedEnd,
			&target, &completed, &daysLeft, &customer); err != nil {
			orderRows.Close()
			a.fail(w, r, err)
			return
		}
		targetValue := decimal.RequireFromString(target)
		completedValue := decimal.RequireFromString(completed)
		progress := decimal.Zero
		if targetValue.GreaterThan(decimal.Zero) {
			progress = completedValue.Div(targetValue).Mul(decimal.NewFromInt(100))
		}
		severity := "medium"
		reason := "Due soon"
		if daysLeft < 0 {
			severity = "high"
			reason = "Overdue"
			overdue++
		} else if progress.LessThan(decimal.NewFromInt(60)) {
			severity = "high"
			reason = "Low progress with near due date"
			atRisk++
		} else {
			atRisk++
		}
		orders = append(orders, map[string]any{"id": id, "order_number": number,
			"description": description, "customer_name": customer, "status": status,
			"planned_start": plannedStart, "planned_end": plannedEnd, "days_left": daysLeft,
			"target_quantity": target, "completed_quantity": completed,
			"progress_percent": progress.StringFixed(1), "severity": severity, "reason": reason})
	}
	orderRows.Close()

	stageRows, err := a.pool.Query(r.Context(), `
		SELECT ws.id, wo.work_order_number, ws.name, ws.status, ws.planned_end::text,
		       (ws.planned_end - CURRENT_DATE) AS days_late, ws.planned_quantity::text,
		       ws.good_quantity::text, COALESCE(wk.name,'Unassigned')
		FROM work_order_stages ws
		JOIN work_orders wo ON wo.tenant_id=ws.tenant_id AND wo.id=ws.work_order_id
		LEFT JOIN workers wk ON wk.tenant_id=ws.tenant_id AND wk.id=ws.assigned_worker_id
		WHERE ws.tenant_id=$1 AND ws.status NOT IN ('completed','skipped','cancelled')
		  AND wo.status NOT IN ('completed','closed','cancelled')
		  AND ws.planned_end IS NOT NULL AND ws.planned_end <= CURRENT_DATE + 7
		ORDER BY ws.planned_end`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	stages := []map[string]any{}
	delayedStages := 0
	for stageRows.Next() {
		var id, orderNumber, name, status, plannedEnd, planned, good, worker string
		var daysLate int
		if err := stageRows.Scan(&id, &orderNumber, &name, &status, &plannedEnd, &daysLate,
			&planned, &good, &worker); err != nil {
			stageRows.Close()
			a.fail(w, r, err)
			return
		}
		plannedValue := decimal.RequireFromString(planned)
		goodValue := decimal.RequireFromString(good)
		progress := decimal.Zero
		if plannedValue.GreaterThan(decimal.Zero) {
			progress = goodValue.Div(plannedValue).Mul(decimal.NewFromInt(100))
		}
		severity := "medium"
		if daysLate < 0 {
			severity = "high"
			delayedStages++
		}
		stages = append(stages, map[string]any{"id": id, "order_number": orderNumber,
			"name": name, "status": status, "planned_end": plannedEnd, "days_late": daysLate,
			"planned_quantity": planned, "good_quantity": good,
			"progress_percent": progress.StringFixed(1), "assigned_worker": worker,
			"severity": severity})
	}
	stageRows.Close()

	bottleneckRows, err := a.pool.Query(r.Context(), `
		SELECT ws.name, count(*) AS active_stages,
		       COALESCE(sum(ws.planned_quantity - ws.good_quantity - ws.reject_quantity),0)::text AS wip,
		       count(*) FILTER (WHERE ws.planned_end < CURRENT_DATE) AS delayed
		FROM work_order_stages ws
		JOIN work_orders wo ON wo.tenant_id=ws.tenant_id AND wo.id=ws.work_order_id
		WHERE ws.tenant_id=$1 AND ws.status NOT IN ('completed','skipped','cancelled')
		  AND wo.status NOT IN ('completed','closed','cancelled')
		GROUP BY ws.name
		HAVING count(*) > 1 OR count(*) FILTER (WHERE ws.planned_end < CURRENT_DATE) > 0
		ORDER BY count(*) FILTER (WHERE ws.planned_end < CURRENT_DATE) DESC, count(*) DESC
		LIMIT 10`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	bottlenecks := []map[string]any{}
	for bottleneckRows.Next() {
		var name, wip string
		var active, delayed int
		if err := bottleneckRows.Scan(&name, &active, &wip, &delayed); err != nil {
			bottleneckRows.Close()
			a.fail(w, r, err)
			return
		}
		bottlenecks = append(bottlenecks, map[string]any{"name": name, "active_stages": active,
			"wip_quantity": wip, "delayed_stages": delayed})
	}
	bottleneckRows.Close()
	writeData(w, http.StatusOK, map[string]any{
		"summary": map[string]any{"overdue_orders": overdue, "at_risk_orders": atRisk,
			"delayed_stages": delayedStages, "bottlenecks": len(bottlenecks)},
		"orders": orders, "stages": stages, "bottlenecks": bottlenecks,
	}, nil)
}
