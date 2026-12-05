package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleProductionGantt(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	if from == "" {
		from = time.Now().AddDate(0, 0, -7).Format("2006-01-02")
	}
	if to == "" {
		to = time.Now().AddDate(0, 0, 21).Format("2006-01-02")
	}
	fromDate, err := parseDate(from, "from")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	toDate, err := parseDate(to, "to")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if toDate.Before(fromDate) || toDate.Sub(fromDate) > 120*24*time.Hour {
		a.fail(w, r, invalid("to", "OUT_OF_RANGE", "Gantt range must be at most 120 days."))
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT ws.id, wo.work_order_number, wo.description, wo.priority,
		       ws.name, ws.sequence, ws.status,
		       COALESCE(ws.planned_start, wo.planned_start)::text,
		       COALESCE(ws.planned_end, wo.planned_end)::text,
		       ws.planned_quantity::text, ws.good_quantity::text,
		       COALESCE(wk.name,'Unassigned'), COALESCE(wc.name,''),
		       COALESCE(wc.id::text,'')
		FROM work_order_stages ws
		JOIN work_orders wo ON wo.tenant_id=ws.tenant_id AND wo.id=ws.work_order_id
		LEFT JOIN workers wk ON wk.tenant_id=ws.tenant_id AND wk.id=ws.assigned_worker_id
		LEFT JOIN work_centers wc ON wc.tenant_id=ws.tenant_id AND wc.id=ws.work_center_id
		WHERE ws.tenant_id=$1 AND wo.status NOT IN ('closed','cancelled')
		  AND COALESCE(ws.planned_start, wo.planned_start, wo.created_at::date) <= $3::date
		  AND COALESCE(ws.planned_end, wo.planned_end, wo.created_at::date) >= $2::date
		ORDER BY wo.work_order_number, ws.sequence`, p.ActiveTenant.ID, from, to)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	conflicts := 0
	for rows.Next() {
		var id, orderNumber, description, priority, name, status, start, end, planned, good, worker, center, centerID string
		var sequence int
		if err := rows.Scan(&id, &orderNumber, &description, &priority, &name, &sequence,
			&status, &start, &end, &planned, &good, &worker, &center, &centerID); err != nil {
			a.fail(w, r, err)
			return
		}
		if start == "" {
			start = from
		}
		if end == "" {
			end = start
		}
		out = append(out, map[string]any{"id": id, "order_number": orderNumber,
			"description": description, "priority": priority, "stage_name": name,
			"sequence": sequence, "status": status, "planned_start": start,
			"planned_end": end, "planned_quantity": planned, "good_quantity": good,
			"worker": worker, "work_center": center, "work_center_id": centerID})
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = a.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM work_order_stages a
		JOIN work_order_stages b ON b.tenant_id=a.tenant_id AND b.id<>a.id
		  AND COALESCE(a.assigned_worker_id,a.work_center_id) IS NOT NULL
		  AND (a.assigned_worker_id=b.assigned_worker_id OR a.work_center_id=b.work_center_id)
		  AND a.planned_start <= b.planned_end AND a.planned_end >= b.planned_start
		JOIN work_orders wo ON wo.tenant_id=a.tenant_id AND wo.id=a.work_order_id
		WHERE a.tenant_id=$1 AND a.status NOT IN ('completed','skipped','cancelled')
		  AND b.status NOT IN ('completed','skipped','cancelled')
		  AND wo.status NOT IN ('closed','cancelled')`, p.ActiveTenant.ID).Scan(&conflicts)
	writeData(w, http.StatusOK, map[string]any{"from": from, "to": to,
		"stages": out, "conflicts": conflicts}, nil)
}

func (a *API) handleScheduleStage(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		PlannedStart string `json:"planned_start"`
		PlannedEnd   string `json:"planned_end"`
		Force        bool   `json:"force"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	start, err := parseDate(req.PlannedStart, "planned_start")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	end, err := parseDate(req.PlannedEnd, "planned_end")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if end.Before(start) {
		a.fail(w, r, invalid("planned_end", "DATE_ORDER", "Planned end must not precede planned start."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var workerID, workCenterID string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT COALESCE(assigned_worker_id::text,''), COALESCE(work_center_id::text,'')
		FROM work_order_stages WHERE tenant_id=$1 AND id=$2`, tenantID, id).
		Scan(&workerID, &workCenterID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if !req.Force && (workerID != "" || workCenterID != "") {
		var conflicts int
		_ = a.pool.QueryRow(r.Context(), `
			SELECT count(*) FROM work_order_stages other
			JOIN work_orders wo ON wo.tenant_id=other.tenant_id AND wo.id=other.work_order_id
			WHERE other.tenant_id=$1 AND other.id<>$2
			  AND other.status NOT IN ('completed','skipped','cancelled')
			  AND wo.status NOT IN ('closed','cancelled')
			  AND (
			    ($3 <> '' AND other.assigned_worker_id=$3::uuid)
			    OR ($4 <> '' AND other.work_center_id=$4::uuid)
			  )
			  AND other.planned_start <= $6::date AND other.planned_end >= $5::date`,
			tenantID, id, workerID, workCenterID, start.Format("2006-01-02"), end.Format("2006-01-02")).Scan(&conflicts)
		if conflicts > 0 {
			writeError(w, r, http.StatusUnprocessableEntity, "SCHEDULE_CONFLICT",
				"The worker or work center is already scheduled in this period. Confirm to override.")
			return
		}
	}
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var workOrderID string
		if err := tx.QueryRow(r.Context(), `
			UPDATE work_order_stages SET planned_start=$3, planned_end=$4
			WHERE tenant_id=$1 AND id=$2 RETURNING work_order_id::text`,
			tenantID, id, start.Format("2006-01-02"), end.Format("2006-01-02")).Scan(&workOrderID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE work_orders SET planned_start=COALESCE((
			  SELECT min(planned_start) FROM work_order_stages WHERE tenant_id=$1 AND work_order_id=$2), planned_start),
			  planned_end=COALESCE((
			  SELECT max(planned_end) FROM work_order_stages WHERE tenant_id=$1 AND work_order_id=$2), planned_end),
			  version=version+1, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, workOrderID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "production.stage_rescheduled", EntityType: "work_order_stage", EntityID: &id,
			After: map[string]any{"planned_start": start.Format("2006-01-02"),
				"planned_end": end.Format("2006-01-02"), "force": req.Force},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"planned_start": start.Format("2006-01-02"),
		"planned_end": end.Format("2006-01-02")}, nil)
}
