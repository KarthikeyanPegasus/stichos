package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/numbering"
)

const workerSessionCookie = "sewio_worker_session"

func (a *API) handleWorkerLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TenantSlug string `json:"tenant_slug"`
		WorkerCode string `json:"worker_code"`
		PIN        string `json:"pin"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.TenantSlug = strings.ToLower(strings.TrimSpace(req.TenantSlug))
	req.WorkerCode = strings.TrimSpace(req.WorkerCode)
	if req.TenantSlug == "" || req.WorkerCode == "" || req.PIN == "" {
		a.fail(w, r, invalid("credentials", "REQUIRED", "Company code, worker code and PIN are required."))
		return
	}
	var tenantID, workerID, name, pinHash string
	err := a.pool.QueryRow(r.Context(), `
		SELECT t.id, w.id, w.name, COALESCE(w.pin_hash,'')
		FROM tenants t JOIN workers w ON w.tenant_id = t.id
		WHERE t.slug = $1 AND t.status NOT IN ('closed','suspended')
		  AND upper(w.worker_code) = upper($2) AND w.status = 'active'`,
		req.TenantSlug, req.WorkerCode).Scan(&tenantID, &workerID, &name, &pinHash)
	if err != nil || pinHash == "" || !auth.CheckPassword(pinHash, req.PIN) {
		_ = audit.Record(r.Context(), a.pool, audit.Entry{
			Action: "auth.login_failed", EntityType: "auth",
			IPHash:   hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs)),
			Metadata: map[string]any{"worker_hash": hashIP(strings.ToLower(req.WorkerCode)), "source": "worker_portal"},
		})
		writeError(w, r, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Worker code or PIN is incorrect.")
		return
	}
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	expires := time.Now().Add(12 * time.Hour)
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO worker_sessions (tenant_id, worker_id, token_hash, expires_at)
		VALUES ($1,$2,$3,$4)`, tenantID, workerID, hash, expires); err != nil {
		a.fail(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: workerSessionCookie, Value: token, Path: "/api/v1/worker",
		Expires: expires, MaxAge: int(time.Until(expires).Seconds()),
		HttpOnly: true, Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
	writeData(w, http.StatusOK, map[string]any{
		"worker_id": workerID, "name": name, "tenant_slug": req.TenantSlug,
	}, nil)
}

func (a *API) workerSession(r *http.Request) (string, string, string, bool) {
	token := ""
	if cookie, err := r.Cookie(workerSessionCookie); err == nil {
		token = cookie.Value
	}
	if token == "" {
		if header := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(header, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		}
	}
	if token == "" {
		return "", "", "", false
	}
	var tenantID, workerID, name string
	err := a.pool.QueryRow(r.Context(), `
		SELECT ws.tenant_id, ws.worker_id, w.name
		FROM worker_sessions ws JOIN workers w ON w.tenant_id = ws.tenant_id AND w.id = ws.worker_id
		WHERE ws.token_hash = $1 AND ws.revoked_at IS NULL AND ws.expires_at > now()
		  AND w.status = 'active'`, auth.HashToken(token)).Scan(&tenantID, &workerID, &name)
	if err != nil {
		return "", "", "", false
	}
	return tenantID, workerID, name, true
}

func (a *API) requireWorker(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
	tenantID, workerID, name, ok := a.workerSession(r)
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "WORKER_UNAUTHENTICATED", "Sign in with your worker code and PIN.")
		return "", "", "", false
	}
	return tenantID, workerID, name, true
}

func (a *API) handleWorkerLogout(w http.ResponseWriter, r *http.Request) {
	token := ""
	if cookie, err := r.Cookie(workerSessionCookie); err == nil {
		token = cookie.Value
	}
	if token == "" {
		if header := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(header, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		}
	}
	if token != "" {
		_, _ = a.pool.Exec(r.Context(), `
			UPDATE worker_sessions SET revoked_at=now() WHERE token_hash=$1`, auth.HashToken(token))
	}
	http.SetCookie(w, &http.Cookie{
		Name: workerSessionCookie, Value: "", Path: "/api/v1/worker", MaxAge: -1,
		HttpOnly: true, Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
	writeData(w, http.StatusOK, map[string]string{"status": "signed_out"}, nil)
}

func (a *API) handleWorkerMe(w http.ResponseWriter, r *http.Request) {
	tenantID, workerID, name, ok := a.requireWorker(w, r)
	if !ok {
		return
	}
	var tenantName, slug string
	_ = a.pool.QueryRow(r.Context(), `SELECT display_name, slug FROM tenants WHERE id=$1`, tenantID).Scan(&tenantName, &slug)
	writeData(w, http.StatusOK, map[string]any{
		"worker_id": workerID, "name": name, "tenant": tenantName, "tenant_slug": slug,
	}, nil)
}

func (a *API) handleWorkerWork(w http.ResponseWriter, r *http.Request) {
	tenantID, workerID, name, ok := a.requireWorker(w, r)
	if !ok {
		return
	}
	type job struct {
		WorkOrderID string `json:"work_order_id"`
		OrderNumber string `json:"order_number"`
		Description string `json:"description"`
		OrderStatus string `json:"order_status"`
		Priority    string `json:"priority"`
		StageID     string `json:"stage_id"`
		StageName   string `json:"stage_name"`
		Sequence    int    `json:"sequence"`
		StageStatus string `json:"stage_status"`
		Assigned    bool   `json:"assigned"`
	}
	jobs := []job{}
	rows, err := a.pool.Query(r.Context(), `
		SELECT wo.id, wo.work_order_number, wo.description, wo.status, wo.priority,
		       ws.id, ws.name, ws.sequence, ws.status,
		       (ws.assigned_worker_id = $2) AS assigned
		FROM work_order_stages ws
		JOIN work_orders wo ON wo.tenant_id = ws.tenant_id AND wo.id = ws.work_order_id
		WHERE ws.tenant_id = $1
		  AND (ws.assigned_worker_id = $2 OR ws.assigned_worker_id IS NULL)
		  AND wo.status IN ('released','in_progress','partially_completed')
		  AND ws.status <> 'completed'
		ORDER BY (ws.assigned_worker_id = $2) DESC, wo.priority DESC, ws.sequence`, tenantID, workerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for rows.Next() {
		var item job
		if err := rows.Scan(&item.WorkOrderID, &item.OrderNumber, &item.Description, &item.OrderStatus,
			&item.Priority, &item.StageID, &item.StageName, &item.Sequence, &item.StageStatus,
			&item.Assigned); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		jobs = append(jobs, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	type recentEntry struct {
		ID          string `json:"id"`
		EntryNumber string `json:"entry_number"`
		Date        string `json:"production_date"`
		OrderNumber string `json:"order_number"`
		StageName   string `json:"stage_name"`
		Good        string `json:"good_quantity"`
		Reject      string `json:"reject_quantity"`
	}
	recent := []recentEntry{}
	rows, err = a.pool.Query(r.Context(), `
		SELECT e.id, e.entry_number, e.production_date::text, wo.work_order_number,
		       COALESCE(ws.name,''), e.good_quantity::text, e.reject_quantity::text
		FROM production_entries e
		JOIN work_orders wo ON wo.tenant_id=e.tenant_id AND wo.id=e.work_order_id
		LEFT JOIN work_order_stages ws ON ws.tenant_id=e.tenant_id AND ws.id=e.work_order_stage_id
		WHERE e.tenant_id=$1 AND e.worker_id=$2 AND e.status='posted'
		ORDER BY e.created_at DESC LIMIT 10`, tenantID, workerID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var item recentEntry
			if err := rows.Scan(&item.ID, &item.EntryNumber, &item.Date, &item.OrderNumber,
				&item.StageName, &item.Good, &item.Reject); err != nil {
				a.fail(w, r, err)
				return
			}
			recent = append(recent, item)
		}
	}
	writeData(w, http.StatusOK, map[string]any{
		"worker": name, "jobs": jobs, "recent": recent,
	}, nil)
}

func (a *API) handleWorkerProductionEntry(w http.ResponseWriter, r *http.Request) {
	tenantID, workerID, _, ok := a.requireWorker(w, r)
	if !ok {
		return
	}
	var req productionEntryRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.WorkOrderID); err != nil {
		a.fail(w, r, invalid("work_order_id", "INVALID", "Select a valid work order."))
		return
	}
	date, err := parseDate(req.ProductionDate, "production_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for _, f := range []*string{&req.InputQuantity, &req.GoodQuantity, &req.RejectQuantity, &req.ReworkQuantity} {
		if strings.TrimSpace(*f) == "" {
			*f = "0"
		}
	}
	good, err := parseDecimal(req.GoodQuantity, "good_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	reject, err := parseDecimal(req.RejectQuantity, "reject_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rework, err := parseDecimal(req.ReworkQuantity, "rework_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	inputQty, err := parseDecimal(req.InputQuantity, "input_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	hours := decimal.Zero
	if strings.TrimSpace(req.HoursWorked) != "" {
		hours, err = parseDecimal(req.HoursWorked, "hours_worked", decimal.Zero, decimal.NewFromInt(1000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if good.Add(reject).Add(rework).IsZero() {
		a.fail(w, r, invalid("good_quantity", "REQUIRED", "Enter at least one output or reject quantity."))
		return
	}
	if inputQty.GreaterThan(decimal.Zero) && good.Add(reject).Add(rework).GreaterThan(inputQty) {
		a.fail(w, r, invalid("input_quantity", "INVALID", "Good, reject and rework cannot exceed input."))
		return
	}
	unit := req.Unit
	if unit == "" {
		unit = "pcs"
	}
	if unit != "rolls" && unit != "kg" && unit != "pcs" {
		a.fail(w, r, invalid("unit", "INVALID", "Unit must be rolls, kg or pcs."))
		return
	}
	if req.WorkOrderStageID != "" {
		if _, err := uuid.Parse(req.WorkOrderStageID); err != nil {
			a.fail(w, r, invalid("work_order_stage_id", "INVALID", "Select a valid stage."))
			return
		}
	}
	var entryID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var woStatus string
		if err := tx.QueryRow(r.Context(), `
			SELECT status FROM work_orders WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, req.WorkOrderID).Scan(&woStatus); err != nil {
			return err
		}
		if woStatus == "cancelled" || woStatus == "closed" {
			return invalid("work_order_id", "INVALID_STATE", "This work order is closed.")
		}
		if req.WorkOrderStageID != "" {
			var exists bool
			if err := tx.QueryRow(r.Context(), `
				SELECT EXISTS(SELECT 1 FROM work_order_stages
				 WHERE tenant_id=$1 AND work_order_id=$2 AND id=$3
				   AND (assigned_worker_id=$4 OR assigned_worker_id IS NULL))`,
				tenantID, req.WorkOrderID, req.WorkOrderStageID, workerID).Scan(&exists); err != nil || !exists {
				return invalid("work_order_stage_id", "NOT_FOUND", "This stage is not assigned to you.")
			}
		}
		number, err := numbering.Next(r.Context(), tx, tenantID, "production_entry", "PE-", 5)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO production_entries
				(tenant_id, entry_number, work_order_id, work_order_stage_id, worker_id, machine_id,
				 shift_id, unit, production_date, input_quantity, good_quantity, reject_quantity,
				 rework_quantity, hours_worked, notes)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,NULLIF($6,'')::uuid,NULLIF($7,'')::uuid,
			        $8,$9,$10,$11,$12,$13,$14,$15) RETURNING id`,
			tenantID, number, req.WorkOrderID, req.WorkOrderStageID, workerID, req.MachineID,
			req.ShiftID, unit, date, inputQty.String(), good.String(), reject.String(),
			rework.String(), hours.String(), nullIfEmpty(req.Notes)).Scan(&entryID); err != nil {
			return err
		}
		if req.WorkOrderStageID != "" {
			if _, err := tx.Exec(r.Context(), `
				UPDATE work_order_stages
				SET input_quantity=input_quantity+$4, good_quantity=good_quantity+$5,
				    reject_quantity=reject_quantity+$6, rework_quantity=rework_quantity+$7,
				    status='in_progress', actual_start=COALESCE(actual_start, now()),
				    assigned_worker_id=COALESCE(assigned_worker_id, $8)
				WHERE tenant_id=$1 AND work_order_id=$2 AND id=$3`,
				tenantID, req.WorkOrderID, req.WorkOrderStageID, inputQty.String(), good.String(),
				reject.String(), rework.String(), workerID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE work_orders
			SET completed_quantity=completed_quantity+$3, rejected_quantity=rejected_quantity+$4,
			    status=CASE WHEN completed_quantity+$3 >= target_quantity THEN 'completed'
			                WHEN completed_quantity+$3 > 0 THEN 'partially_completed'
			                ELSE 'in_progress' END,
			    actual_start=COALESCE(actual_start, now()), version=version+1
			WHERE tenant_id=$1 AND id=$2`, tenantID, req.WorkOrderID, good.String(), reject.String()); err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'production.entry_posted','production_entry',$2,$3)`,
			tenantID, entryID, map[string]any{"entry_id": entryID, "work_order_id": req.WorkOrderID,
				"worker_id": workerID, "source": "worker_portal"})
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	entry, err := scanProductionEntry(a.pool.QueryRow(r.Context(), productionEntrySelect+`
		WHERE e.tenant_id=$1 AND e.id=$2`, tenantID, entryID))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, entry, nil)
}
