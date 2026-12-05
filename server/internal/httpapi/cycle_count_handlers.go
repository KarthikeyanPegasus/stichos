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

func (a *API) handleListCycleCountSchedules(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT s.id, s.name, s.location_id, w.name, s.frequency, s.next_due::text, s.active,
		       COALESCE(s.assignee_user_id::text,''), COALESCE(u.display_name,''), s.last_started_at
		FROM cycle_count_schedules s
		JOIN warehouses w ON w.tenant_id=s.tenant_id AND w.id=s.location_id
		LEFT JOIN users u ON u.id=s.assignee_user_id
		WHERE s.tenant_id=$1 ORDER BY s.next_due, s.name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	today := time.Now().Format("2006-01-02")
	for rows.Next() {
		var id, name, locationID, locationName, frequency, nextDue, assigneeID, assigneeName string
		var active bool
		var lastStarted *time.Time
		if err := rows.Scan(&id, &name, &locationID, &locationName, &frequency, &nextDue,
			&active, &assigneeID, &assigneeName, &lastStarted); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "name": name, "location_id": locationID,
			"location_name": locationName, "frequency": frequency, "next_due": nextDue,
			"active": active, "assignee_user_id": assigneeID, "assignee_name": assigneeName,
			"last_started_at": lastStarted, "due": active && nextDue <= today})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleSaveCycleCountSchedule(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.edit") {
		return
	}
	var req struct {
		Name       string `json:"name"`
		LocationID string `json:"location_id"`
		Frequency  string `json:"frequency"`
		NextDue    string `json:"next_due"`
		AssigneeID string `json:"assignee_user_id"`
		Active     bool   `json:"active"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if len(req.Name) < 2 || len(req.Name) > 160 {
		a.fail(w, r, invalid("name", "OUT_OF_RANGE", "Schedule name must be 2–160 characters."))
		return
	}
	if _, err := uuid.Parse(req.LocationID); err != nil {
		a.fail(w, r, invalid("location_id", "INVALID", "Select a valid warehouse."))
		return
	}
	if req.Frequency != "daily" && req.Frequency != "weekly" && req.Frequency != "monthly" {
		a.fail(w, r, invalid("frequency", "INVALID", "Frequency must be daily, weekly or monthly."))
		return
	}
	nextDue := time.Now().Format("2006-01-02")
	if strings.TrimSpace(req.NextDue) != "" {
		parsed, err := parseDate(req.NextDue, "next_due")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		nextDue = parsed.Format("2006-01-02")
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO cycle_count_schedules (tenant_id, name, location_id, frequency, next_due,
		  assignee_user_id, active, created_by)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8) RETURNING id`,
		p.ActiveTenant.ID, req.Name, req.LocationID, req.Frequency, nextDue, req.AssigneeID,
		req.Active, p.User.ID).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleUpdateCycleCountSchedule(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Name     *string `json:"name"`
		Active   *bool   `json:"active"`
		NextDue  *string `json:"next_due"`
		Assignee *string `json:"assignee_user_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var nextDue any
	if req.NextDue != nil {
		parsed, err := parseDate(*req.NextDue, "next_due")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		nextDue = parsed.Format("2006-01-02")
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE cycle_count_schedules SET name=COALESCE($3,name), active=COALESCE($4,active),
		    next_due=COALESCE($5,next_due), assignee_user_id=COALESCE(NULLIF($6,'')::uuid,assignee_user_id),
		    updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, req.Name, req.Active, nextDue, req.Assignee)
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

func (a *API) handleDeleteCycleCountSchedule(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM cycle_count_schedules WHERE tenant_id=$1 AND id=$2`,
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

func nextCycleDue(current time.Time, frequency string) time.Time {
	switch frequency {
	case "daily":
		return current.AddDate(0, 0, 1)
	case "monthly":
		return current.AddDate(0, 1, 0)
	default:
		return current.AddDate(0, 0, 7)
	}
}

func (a *API) handleStartCycleCount(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var countID, number string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var name, locationID, frequency string
		var active bool
		if err := tx.QueryRow(r.Context(), `
			SELECT name, location_id::text, frequency, active FROM cycle_count_schedules
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).
			Scan(&name, &locationID, &frequency, &active); err != nil {
			return err
		}
		if !active {
			return invalid("schedule", "INACTIVE", "This schedule is inactive.")
		}
		generated, err := numbering.Next(r.Context(), tx, tenantID, "stock_count", "SC-", 5)
		if err != nil {
			return err
		}
		number = generated
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO stock_counts (tenant_id, count_number, location_id, status, notes, created_by, schedule_id)
			VALUES ($1,$2,$3,'draft',$4,$5,$6) RETURNING id`,
			tenantID, number, locationID, "Cycle count: "+name, p.User.ID, id).Scan(&countID); err != nil {
			return err
		}
		rows, err := tx.Query(r.Context(), `
			SELECT material_id::text, SUM(on_hand_quantity)::text
			FROM inventory_balances
			WHERE tenant_id=$1 AND location_id=$2 AND lot_id='00000000-0000-0000-0000-000000000000'
			GROUP BY material_id`, tenantID, locationID)
		if err != nil {
			return err
		}
		type item struct {
			materialID string
			expected   string
		}
		items := []item{}
		for rows.Next() {
			var value item
			if err := rows.Scan(&value.materialID, &value.expected); err != nil {
				rows.Close()
				return err
			}
			items = append(items, value)
		}
		rows.Close()
		if len(items) == 0 {
			return invalid("schedule", "NO_STOCK", "The warehouse has no zero-lot balances to count.")
		}
		for _, value := range items {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO stock_count_lines (tenant_id, count_id, material_id, location_id,
				  expected_quantity, counted_quantity)
				VALUES ($1,$2,$3,$4,$5,0)`, tenantID, countID, value.materialID, locationID, value.expected); err != nil {
				return err
			}
		}
		due, _ := time.Parse("2006-01-02", time.Now().Format("2006-01-02"))
		if _, err := tx.Exec(r.Context(), `
			UPDATE cycle_count_schedules SET next_due=$3, last_started_at=now(), updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, nextCycleDue(due, frequency).Format("2006-01-02")); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "stock_count.cycle_started", EntityType: "stock_count", EntityID: &countID,
			After:         map[string]any{"schedule_id": id, "lines": len(items)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": countID, "count_number": number}, nil)
}

func (a *API) varianceThreshold(ctx context.Context, tenantID string) decimal.Decimal {
	raw := ""
	_ = a.pool.QueryRow(ctx, `SELECT value #>> '{}' FROM tenant_settings WHERE tenant_id=$1 AND key='inventory.variance_threshold'`,
		tenantID).Scan(&raw)
	if parsed, err := decimal.NewFromString(strings.TrimSpace(strings.Trim(raw, `"`))); err == nil && parsed.GreaterThanOrEqual(decimal.Zero) {
		return parsed
	}
	return decimal.NewFromInt(1000)
}

func (a *API) handleVarianceDecision(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.approve") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Decision != "approve" && req.Decision != "reject" {
		a.fail(w, r, invalid("decision", "INVALID", "Decision must be approve or reject."))
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status, requestedBy string
		var countID string
		if err := tx.QueryRow(r.Context(), `
			SELECT id::text, status, COALESCE(requested_by::text,'') FROM stock_count_approvals
			WHERE tenant_id=$1 AND count_id=$2 FOR UPDATE`, tenantID, id).
			Scan(&countID, &status, &requestedBy); err != nil {
			return invalid("approval", "NOT_FOUND", "No variance approval is pending for this count.")
		}
		if status != "pending" {
			return invalid("approval", "INVALID_STATE", "This variance has already been decided.")
		}
		if requestedBy == p.User.ID {
			return invalid("approval", "SEGREGATION", "A different user must approve the variance.")
		}
		next := "approved"
		countStatus := "approved"
		if req.Decision == "reject" {
			next = "rejected"
			countStatus = "cancelled"
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE stock_count_approvals SET status=$3, decided_by=$4, reason=NULLIF($5,''), decided_at=now()
			WHERE tenant_id=$1 AND count_id=$2`, tenantID, id, next, p.User.ID, req.Reason); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE stock_counts SET status=$3, approved_by=$4, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, countStatus, p.User.ID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "stock_count.variance_" + next, EntityType: "stock_count", EntityID: &id,
			After:         map[string]any{"decision": req.Decision, "reason": req.Reason},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": req.Decision + "d"}, nil)
}

func (a *API) handleStockCountApprovalStatus(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var status, reason, requestedBy, decidedBy string
	var value, threshold string
	err := a.pool.QueryRow(r.Context(), `
		SELECT a.status, COALESCE(a.reason,''), COALESCE(a.requested_by::text,''),
		       COALESCE(a.decided_by::text,''), a.variance_value::text, a.threshold::text
		FROM stock_count_approvals a WHERE a.tenant_id=$1 AND a.count_id=$2`,
		p.ActiveTenant.ID, id).Scan(&status, &reason, &requestedBy, &decidedBy, &value, &threshold)
	if err == pgx.ErrNoRows {
		writeData(w, http.StatusOK, map[string]any{"required": false}, nil)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"required": true, "status": status,
		"reason": reason, "requested_by": requestedBy, "decided_by": decidedBy,
		"variance_value": value, "threshold": threshold}, nil)
}

func (a *API) handleGetStockCount(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var number, locationID, status, notes string
	var createdAt time.Time
	var variance string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT count_number, location_id::text, status, COALESCE(notes,''), variance_value::text, created_at
		FROM stock_counts WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id).
		Scan(&number, &locationID, &status, &notes, &variance, &createdAt); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.material_id, m.code, m.name, l.expected_quantity::text,
		       l.counted_quantity::text, COALESCE(l.notes,'')
		FROM stock_count_lines l
		JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		WHERE l.tenant_id=$1 AND l.count_id=$2 ORDER BY m.name`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	lines := []map[string]any{}
	for rows.Next() {
		var lineID, materialID, code, name, expected, counted, note string
		if err := rows.Scan(&lineID, &materialID, &code, &name, &expected, &counted, &note); err != nil {
			a.fail(w, r, err)
			return
		}
		lines = append(lines, map[string]any{"id": lineID, "material_id": materialID,
			"material_code": code, "material_name": name, "expected_quantity": expected,
			"counted_quantity": counted, "notes": note})
	}
	writeData(w, http.StatusOK, map[string]any{"id": id, "count_number": number,
		"location_id": locationID, "status": status, "notes": notes,
		"variance_value": variance, "created_at": createdAt, "lines": lines}, nil)
}

func (a *API) handleUpdateStockCountLines(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Lines []struct {
			ID              string `json:"id"`
			MaterialID      string `json:"material_id"`
			CountedQuantity string `json:"counted_quantity"`
			Notes           string `json:"notes"`
		} `json:"lines"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(r.Context(), `SELECT status FROM stock_counts WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, id).Scan(&status); err != nil {
			return err
		}
		if status != "draft" {
			return invalid("status", "INVALID_STATE", "Only draft counts can be edited.")
		}
		for _, line := range req.Lines {
			counted, err := parseDecimal(line.CountedQuantity, "counted_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
			if err != nil {
				return err
			}
			tag, err := tx.Exec(r.Context(), `
				UPDATE stock_count_lines SET counted_quantity=$3, notes=NULLIF($4,'')
				WHERE tenant_id=$1 AND count_id=$2 AND id=$5`,
				tenantID, id, counted.StringFixed(6), line.Notes, line.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return invalid("lines", "NOT_FOUND", "A count line was not found.")
			}
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}
