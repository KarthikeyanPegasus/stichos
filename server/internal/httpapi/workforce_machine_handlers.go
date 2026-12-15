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
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

type worker struct {
	ID             string    `json:"id"`
	WorkerCode     string    `json:"worker_code"`
	Name           string    `json:"name"`
	Phone          *string   `json:"phone,omitempty"`
	EmploymentType string    `json:"employment_type"`
	WageType       string    `json:"wage_type"`
	Rate           string    `json:"rate"`
	JoiningDate    *string   `json:"joining_date,omitempty"`
	Status         string    `json:"status"`
	Notes          *string   `json:"notes,omitempty"`
	Version        int       `json:"version"`
	CreatedAt      time.Time `json:"created_at"`
}

const workerColumns = `
	id, worker_code, name, phone, employment_type, wage_type, rate::text,
	joining_date::text, status, notes, version, created_at`

func scanWorker(row rowScanner) (worker, error) {
	var w worker
	err := row.Scan(&w.ID, &w.WorkerCode, &w.Name, &w.Phone, &w.EmploymentType, &w.WageType,
		&w.Rate, &w.JoiningDate, &w.Status, &w.Notes, &w.Version, &w.CreatedAt)
	return w, err
}

func (a *API) handleListWorkers(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT `+workerColumns+` FROM workers WHERE tenant_id=$1
		ORDER BY name LIMIT 300`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []worker{}
	for rows.Next() {
		wk, err := scanWorker(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, wk)
	}
	writeData(w, http.StatusOK, out, nil)
}

type workerRequest struct {
	Code           string `json:"worker_code"`
	Name           string `json:"name"`
	Phone          string `json:"phone"`
	EmploymentType string `json:"employment_type"`
	WageType       string `json:"wage_type"`
	Rate           string `json:"rate"`
	JoiningDate    string `json:"joining_date"`
	Status         string `json:"status"`
	Notes          string `json:"notes"`
	PIN            string `json:"pin"`
}

func validateWorker(req *workerRequest) error {
	req.Name = strings.TrimSpace(req.Name)
	req.PIN = strings.TrimSpace(req.PIN)
	if req.PIN != "" && (len(req.PIN) < 4 || len(req.PIN) > 12) {
		return invalid("pin", "OUT_OF_RANGE", "Worker PIN must be between 4 and 12 characters.")
	}
	if req.Name == "" || len(req.Name) > 160 {
		return invalid("name", "REQUIRED", "Worker name is required.")
	}
	if req.EmploymentType == "" {
		req.EmploymentType = "permanent"
	}
	switch req.EmploymentType {
	case "permanent", "contract", "daily", "temporary":
	default:
		return invalid("employment_type", "INVALID", "Employment type is not supported.")
	}
	if req.WageType == "" {
		req.WageType = "monthly"
	}
	switch req.WageType {
	case "monthly", "daily", "hourly", "piece_rate":
	default:
		return invalid("wage_type", "INVALID", "Wage type is not supported.")
	}
	if req.Status == "" {
		req.Status = "active"
	}
	if req.Rate == "" {
		req.Rate = "0"
	}
	if _, err := parseDecimal(req.Rate, "rate", decimal.Zero, decimal.NewFromInt(1_000_000_000), true); err != nil {
		return err
	}
	return nil
}

func (a *API) handleCreateWorker(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.create") {
		return
	}
	var req workerRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := validateWorker(&req); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		code := strings.ToUpper(strings.TrimSpace(req.Code))
		if code == "" {
			generated, err := numbering.Next(r.Context(), tx, tenantID, "worker", "WKR-", 4)
			if err != nil {
				return err
			}
			code = generated
		}
		var joining *time.Time
		if req.JoiningDate != "" {
			d, err := parseDate(req.JoiningDate, "joining_date")
			if err != nil {
				return err
			}
			joining = &d
		}
		var pinHash *string
		if req.PIN != "" {
			hash, err := auth.HashPassword(req.PIN)
			if err != nil {
				return err
			}
			pinHash = &hash
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO workers
				(tenant_id, worker_code, name, phone, employment_type, wage_type, rate, joining_date, status, notes, pin_hash)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
			tenantID, code, req.Name, nullIfEmpty(req.Phone), req.EmploymentType, req.WageType,
			req.Rate, joining, req.Status, nullIfEmpty(req.Notes), pinHash).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "worker.created", EntityType: "worker", EntityID: &id, After: req,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A worker with this code already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	wk, err := scanWorker(a.pool.QueryRow(r.Context(), `SELECT `+workerColumns+` FROM workers WHERE tenant_id=$1 AND id=$2`, tenantID, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, wk, nil)
}

func (a *API) handleGetWorker(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	wk, err := scanWorker(a.pool.QueryRow(r.Context(), `SELECT `+workerColumns+` FROM workers WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id))
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, wk, nil)
}

func (a *API) handleUpdateWorker(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req workerRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := validateWorker(&req); err != nil {
		a.fail(w, r, err)
		return
	}
	var wk worker
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		var pinHash *string
		if req.PIN != "" {
			hash, err := auth.HashPassword(req.PIN)
			if err != nil {
				return err
			}
			pinHash = &hash
		}
		wk, err = scanWorker(tx.QueryRow(r.Context(), `
			UPDATE workers SET name=$3, phone=$4, employment_type=$5, wage_type=$6, rate=$7,
			 status=$8, notes=$9,
			 pin_hash=CASE WHEN $10::text IS NULL THEN pin_hash ELSE $10 END,
			 version=version+1
			WHERE tenant_id=$1 AND id=$2 RETURNING `+workerColumns,
			p.ActiveTenant.ID, id, req.Name, nullIfEmpty(req.Phone), req.EmploymentType,
			req.WageType, req.Rate, req.Status, nullIfEmpty(req.Notes), pinHash))
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
			Action: "worker.updated", EntityType: "worker", EntityID: &id, After: req,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, wk, nil)
}

// ---------------------------------------------------------------------------
// Attendance
// ---------------------------------------------------------------------------

type attendance struct {
	ID             string  `json:"id"`
	WorkerID       string  `json:"worker_id"`
	WorkerName     string  `json:"worker_name"`
	AttendanceDate string  `json:"attendance_date"`
	Shift          *string `json:"shift,omitempty"`
	Status         string  `json:"status"`
	Hours          string  `json:"hours"`
	OvertimeHours  string  `json:"overtime_hours"`
	Notes          *string `json:"notes,omitempty"`
}

func (a *API) handleListAttendance(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	date := strings.TrimSpace(r.URL.Query().Get("date"))
	workerID := strings.TrimSpace(r.URL.Query().Get("worker_id"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT a.id, a.worker_id, w.name, a.attendance_date::text, a.shift, a.status,
		       a.hours::text, a.overtime_hours::text, a.notes
		FROM worker_attendance a
		JOIN workers w ON w.tenant_id=a.tenant_id AND w.id=a.worker_id
		WHERE a.tenant_id=$1
		  AND (NULLIF($2,'')::date IS NULL OR a.attendance_date=NULLIF($2,'')::date)
		  AND (NULLIF($3,'')::uuid IS NULL OR a.worker_id=NULLIF($3,'')::uuid)
		ORDER BY a.attendance_date DESC, w.name LIMIT 500`, p.ActiveTenant.ID, date, workerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []attendance{}
	for rows.Next() {
		var at attendance
		if err := rows.Scan(&at.ID, &at.WorkerID, &at.WorkerName, &at.AttendanceDate, &at.Shift,
			&at.Status, &at.Hours, &at.OvertimeHours, &at.Notes); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, at)
	}
	writeData(w, http.StatusOK, out, nil)
}

type attendanceRequest struct {
	WorkerID       string `json:"worker_id"`
	AttendanceDate string `json:"attendance_date"`
	Shift          string `json:"shift"`
	Status         string `json:"status"`
	Hours          string `json:"hours"`
	OvertimeHours  string `json:"overtime_hours"`
	Notes          string `json:"notes"`
}

func (a *API) handleCreateAttendance(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	var req attendanceRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.WorkerID); err != nil {
		a.fail(w, r, invalid("worker_id", "INVALID", "Select a valid worker."))
		return
	}
	date, err := parseDate(req.AttendanceDate, "attendance_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Status == "" {
		req.Status = "present"
	}
	switch req.Status {
	case "present", "absent", "leave", "half_day":
	default:
		a.fail(w, r, invalid("status", "INVALID", "Attendance status is not supported."))
		return
	}
	hours, err := parseDecimal(defaultString(req.Hours, "8"), "hours", decimal.Zero, decimal.NewFromInt(24), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	overtime, err := parseDecimal(defaultString(req.OvertimeHours, "0"), "overtime_hours", decimal.Zero, decimal.NewFromInt(12), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO worker_attendance
				(tenant_id, worker_id, attendance_date, shift, status, hours, overtime_hours, notes)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			ON CONFLICT (tenant_id, worker_id, attendance_date)
			DO UPDATE SET shift=EXCLUDED.shift, status=EXCLUDED.status, hours=EXCLUDED.hours,
			              overtime_hours=EXCLUDED.overtime_hours, notes=EXCLUDED.notes
			RETURNING id`,
			tenantID, req.WorkerID, date, nullIfEmpty(req.Shift), req.Status, hours.String(),
			overtime.String(), nullIfEmpty(req.Notes)).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "attendance.recorded", EntityType: "worker_attendance", EntityID: &id,
			After: req, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

func defaultString(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

// ---------------------------------------------------------------------------
// Machines, downtime and maintenance
// ---------------------------------------------------------------------------

type machine struct {
	ID           string  `json:"id"`
	MachineCode  string  `json:"machine_code"`
	Name         string  `json:"name"`
	MachineType  *string `json:"machine_type,omitempty"`
	Manufacturer *string `json:"manufacturer,omitempty"`
	Model        *string `json:"model,omitempty"`
	SerialNumber *string `json:"serial_number,omitempty"`
	LocationID   *string `json:"location_id,omitempty"`
	Status       string  `json:"status"`
	Notes        *string `json:"notes,omitempty"`
	Version      int     `json:"version"`
}

const machineColumns = `
	id, machine_code, name, machine_type, manufacturer, model, serial_number,
	location_id, status, notes, version`

func scanMachine(row rowScanner) (machine, error) {
	var m machine
	err := row.Scan(&m.ID, &m.MachineCode, &m.Name, &m.MachineType, &m.Manufacturer, &m.Model,
		&m.SerialNumber, &m.LocationID, &m.Status, &m.Notes, &m.Version)
	return m, err
}

func (a *API) handleListMachines(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "machines.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT `+machineColumns+` FROM machines WHERE tenant_id=$1 ORDER BY name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []machine{}
	for rows.Next() {
		m, err := scanMachine(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, m)
	}
	writeData(w, http.StatusOK, out, nil)
}

type machineRequest struct {
	Code         string `json:"machine_code"`
	Name         string `json:"name"`
	MachineType  string `json:"machine_type"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	SerialNumber string `json:"serial_number"`
	LocationID   string `json:"location_id"`
	Status       string `json:"status"`
	Notes        string `json:"notes"`
}

func validateMachineStatus(status string) (string, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	if status == "" {
		status = "available"
	}
	switch status {
	case "available", "in_use", "breakdown", "maintenance", "inactive":
		return status, nil
	default:
		return "", invalid("status", "INVALID", "Status must be available, in_use, breakdown, maintenance or inactive.")
	}
}

func (a *API) handleCreateMachine(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "machines.create") {
		return
	}
	var req machineRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 160 {
		a.fail(w, r, invalid("name", "REQUIRED", "Machine name is required."))
		return
	}
	status, err := validateMachineStatus(req.Status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	req.Status = status
	tenantID := p.ActiveTenant.ID
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		code := strings.ToUpper(strings.TrimSpace(req.Code))
		if code == "" {
			generated, err := numbering.Next(r.Context(), tx, tenantID, "machine", "MCH-", 4)
			if err != nil {
				return err
			}
			code = generated
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO machines
				(tenant_id, machine_code, name, machine_type, manufacturer, model, serial_number,
				 location_id, status, notes)
			VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,'')::uuid,$9,$10) RETURNING id`,
			tenantID, code, req.Name, nullIfEmpty(req.MachineType), nullIfEmpty(req.Manufacturer),
			nullIfEmpty(req.Model), nullIfEmpty(req.SerialNumber), req.LocationID, req.Status,
			nullIfEmpty(req.Notes)).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "machine.created", EntityType: "machine", EntityID: &id, After: req,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A machine with this code already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	m, err := scanMachine(a.pool.QueryRow(r.Context(), `SELECT `+machineColumns+` FROM machines WHERE tenant_id=$1 AND id=$2`, tenantID, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, m, nil)
}

func (a *API) handleGetMachine(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "machines.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	m, err := scanMachine(a.pool.QueryRow(r.Context(), `SELECT `+machineColumns+` FROM machines WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id))
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, m, nil)
}

func (a *API) handleUpdateMachine(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "machines.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req machineRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		a.fail(w, r, invalid("name", "REQUIRED", "Machine name is required."))
		return
	}
	status, err := validateMachineStatus(req.Status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	req.Status = status
	var m machine
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		m, err = scanMachine(tx.QueryRow(r.Context(), `
			UPDATE machines SET name=$3, machine_type=$4, manufacturer=$5, model=$6,
			 serial_number=$7, location_id=NULLIF($8,'')::uuid, status=$9, notes=$10, version=version+1
			WHERE tenant_id=$1 AND id=$2 RETURNING `+machineColumns,
			p.ActiveTenant.ID, id, req.Name, nullIfEmpty(req.MachineType), nullIfEmpty(req.Manufacturer),
			nullIfEmpty(req.Model), nullIfEmpty(req.SerialNumber), req.LocationID, req.Status, nullIfEmpty(req.Notes)))
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
			Action: "machine.updated", EntityType: "machine", EntityID: &id, After: req,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, m, nil)
}

type downtimeRequest struct {
	StartAt  string `json:"start_at"`
	EndAt    string `json:"end_at"`
	Category string `json:"category"`
	Reason   string `json:"reason"`
}

func (a *API) handleMachineDowntime(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "machines.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req downtimeRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Category == "" {
		a.fail(w, r, invalid("category", "REQUIRED", "Downtime category is required."))
		return
	}
	start := time.Now()
	if req.StartAt != "" {
		if t, err := time.Parse(time.RFC3339, req.StartAt); err == nil {
			start = t
		}
	}
	var end *time.Time
	if req.EndAt != "" {
		if t, err := time.Parse(time.RFC3339, req.EndAt); err == nil {
			end = &t
		}
	}
	tenantID := p.ActiveTenant.ID
	var downtimeID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO machine_downtime (tenant_id, machine_id, start_at, end_at, category, reason, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
			tenantID, id, start, end, req.Category, nullIfEmpty(req.Reason), p.User.ID).Scan(&downtimeID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE machines SET status='breakdown', version=version+1 WHERE tenant_id=$1 AND id=$2`,
			tenantID, id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'machine.breakdown','machine',$2,$3)`,
			tenantID, id, map[string]any{"machine_id": id, "category": req.Category}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "machine.breakdown", EntityType: "machine", EntityID: &id,
			After: req, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": downtimeID}, nil)
}

type maintenanceSchedule struct {
	ID            string  `json:"id"`
	MachineID     string  `json:"machine_id"`
	MachineName   string  `json:"machine_name"`
	FrequencyDays int     `json:"frequency_days"`
	NextDue       string  `json:"next_due"`
	Checklist     *string `json:"checklist,omitempty"`
	Active        bool    `json:"active"`
}

func (a *API) handleListMaintenanceSchedules(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "machines.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT s.id, s.machine_id, m.name, s.frequency_days, s.next_due::text, s.checklist, s.active
		FROM maintenance_schedules s
		JOIN machines m ON m.tenant_id=s.tenant_id AND m.id=s.machine_id
		WHERE s.tenant_id=$1 ORDER BY s.next_due`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []maintenanceSchedule{}
	for rows.Next() {
		var s maintenanceSchedule
		if err := rows.Scan(&s.ID, &s.MachineID, &s.MachineName, &s.FrequencyDays, &s.NextDue, &s.Checklist, &s.Active); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, s)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateMaintenanceSchedule(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "machines.edit") {
		return
	}
	var req struct {
		MachineID     string `json:"machine_id"`
		FrequencyDays int    `json:"frequency_days"`
		NextDue       string `json:"next_due"`
		Checklist     string `json:"checklist"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.MachineID); err != nil {
		a.fail(w, r, invalid("machine_id", "INVALID", "Select a valid machine."))
		return
	}
	if req.FrequencyDays <= 0 {
		a.fail(w, r, invalid("frequency_days", "OUT_OF_RANGE", "Frequency must be greater than zero."))
		return
	}
	due, err := parseDate(req.NextDue, "next_due")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var id string
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO maintenance_schedules (tenant_id, machine_id, frequency_days, next_due, checklist)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		p.ActiveTenant.ID, req.MachineID, req.FrequencyDays, due, nullIfEmpty(req.Checklist)).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

func (a *API) handleCreateMaintenanceRecord(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "machines.edit") {
		return
	}
	var req struct {
		MachineID       string `json:"machine_id"`
		MaintenanceDate string `json:"maintenance_date"`
		Technician      string `json:"technician"`
		WorkPerformed   string `json:"work_performed"`
		Cost            string `json:"cost"`
		NextDue         string `json:"next_due"`
		Notes           string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.MachineID); err != nil {
		a.fail(w, r, invalid("machine_id", "INVALID", "Select a valid machine."))
		return
	}
	if strings.TrimSpace(req.WorkPerformed) == "" {
		a.fail(w, r, invalid("work_performed", "REQUIRED", "Work performed is required."))
		return
	}
	date, err := parseDate(req.MaintenanceDate, "maintenance_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	cost := decimal.Zero
	if strings.TrimSpace(req.Cost) != "" {
		cost, err = parseDecimal(req.Cost, "cost", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	var nextDue *time.Time
	if req.NextDue != "" {
		d, err := parseDate(req.NextDue, "next_due")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		nextDue = &d
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO maintenance_records
				(tenant_id, machine_id, maintenance_date, technician, work_performed, cost, next_due, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
			tenantID, req.MachineID, date, nullIfEmpty(req.Technician), req.WorkPerformed,
			cost.StringFixed(4), nextDue, nullIfEmpty(req.Notes), p.User.ID).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE machines SET status='available', version=version+1 WHERE tenant_id=$1 AND id=$2`,
			tenantID, req.MachineID); err != nil {
			return err
		}
		if nextDue != nil {
			if _, err := tx.Exec(r.Context(), `
				UPDATE maintenance_schedules SET next_due=$3
				WHERE tenant_id=$1 AND machine_id=$2 AND active`, tenantID, req.MachineID, nextDue); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "maintenance.completed", EntityType: "maintenance_record", EntityID: &id,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

func (a *API) handleMaintenanceDue(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "machines.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT s.id, s.machine_id, m.name, s.frequency_days, s.next_due::text, s.checklist, s.active,
		       (s.next_due < CURRENT_DATE)
		FROM maintenance_schedules s
		JOIN machines m ON m.tenant_id=s.tenant_id AND m.id=s.machine_id
		WHERE s.tenant_id=$1 AND s.active AND s.next_due <= CURRENT_DATE + 7
		ORDER BY s.next_due`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, machineID, name, due string
		var freq int
		var checklist *string
		var active, overdue bool
		if err := rows.Scan(&id, &machineID, &name, &freq, &due, &checklist, &active, &overdue); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "machine_id": machineID, "machine_name": name,
			"frequency_days": freq, "next_due": due, "checklist": checklist, "active": active, "overdue": overdue})
	}
	writeData(w, http.StatusOK, out, nil)
}
