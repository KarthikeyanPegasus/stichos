package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

// ---------------------------------------------------------------------------
// Working hours
// ---------------------------------------------------------------------------

type workingDay struct {
	DayOfWeek    int    `json:"day_of_week"`
	IsWorkingDay bool   `json:"is_working_day"`
	StartTime    string `json:"start_time"`
	EndTime      string `json:"end_time"`
}

func (a *API) handleGetWorkingHours(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT d,
		       COALESCE(h.is_working_day, d BETWEEN 1 AND 5),
		       COALESCE(to_char(h.start_time, 'HH24:MI'), '09:00'),
		       COALESCE(to_char(h.end_time, 'HH24:MI'), '18:00')
		FROM generate_series(1,7) d
		LEFT JOIN tenant_working_hours h ON h.tenant_id = $1 AND h.day_of_week = d
		ORDER BY d`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []workingDay{}
	for rows.Next() {
		var day workingDay
		if err := rows.Scan(&day.DayOfWeek, &day.IsWorkingDay, &day.StartTime, &day.EndTime); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, day)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleUpdateWorkingHours(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		Days []workingDay `json:"days"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Days) != 7 {
		a.fail(w, r, invalid("days", "INVALID", "Provide all seven working days."))
		return
	}
	seen := map[int]bool{}
	normalized := make([]workingDay, 0, 7)
	for _, day := range req.Days {
		if day.DayOfWeek < 1 || day.DayOfWeek > 7 || seen[day.DayOfWeek] {
			a.fail(w, r, invalid("days", "INVALID", "Day of week must be unique and between 1 and 7."))
			return
		}
		seen[day.DayOfWeek] = true
		start, ok := normalizeShiftTime(day.StartTime)
		if !ok {
			a.fail(w, r, invalid("start_time", "INVALID_TIME", "Use HH:MM for working hours."))
			return
		}
		end, ok := normalizeShiftTime(day.EndTime)
		if !ok {
			a.fail(w, r, invalid("end_time", "INVALID_TIME", "Use HH:MM for working hours."))
			return
		}
		day.StartTime, day.EndTime = start, end
		normalized = append(normalized, day)
	}
	for _, day := range normalized {
		if _, err := a.pool.Exec(r.Context(), `
			INSERT INTO tenant_working_hours (tenant_id, day_of_week, is_working_day, start_time, end_time)
			VALUES ($1,$2,$3,$4::time,$5::time)
			ON CONFLICT (tenant_id, day_of_week) DO UPDATE
			SET is_working_day=EXCLUDED.is_working_day, start_time=EXCLUDED.start_time,
			    end_time=EXCLUDED.end_time, updated_at=now()`,
			p.ActiveTenant.ID, day.DayOfWeek, day.IsWorkingDay, day.StartTime, day.EndTime); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	writeData(w, http.StatusOK, map[string]string{"status": "saved"}, nil)
}

// ---------------------------------------------------------------------------
// Holidays
// ---------------------------------------------------------------------------

type holiday struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Date    string  `json:"date"`
	EndDate *string `json:"end_date,omitempty"`
	IsPaid  bool    `json:"is_paid"`
	Notes   *string `json:"notes,omitempty"`
}

func (a *API) handleListHolidays(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, name, holiday_date::text, end_date::text, is_paid, notes
		FROM tenant_holidays WHERE tenant_id=$1 ORDER BY holiday_date DESC`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []holiday{}
	for rows.Next() {
		var h holiday
		if err := rows.Scan(&h.ID, &h.Name, &h.Date, &h.EndDate, &h.IsPaid, &h.Notes); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, h)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateHoliday(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		Name    string `json:"name"`
		Date    string `json:"date"`
		EndDate string `json:"end_date"`
		IsPaid  *bool  `json:"is_paid"`
		Notes   string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 160 {
		a.fail(w, r, invalid("name", "REQUIRED", "Holiday name is required."))
		return
	}
	date, err := parseDate(req.Date, "date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var endDate *time.Time
	if strings.TrimSpace(req.EndDate) != "" {
		parsed, err := parseDate(req.EndDate, "end_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if parsed.Before(date) {
			a.fail(w, r, invalid("end_date", "DATE_ORDER", "End date must not precede the start date."))
			return
		}
		endDate = &parsed
	}
	isPaid := true
	if req.IsPaid != nil {
		isPaid = *req.IsPaid
	}
	var h holiday
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO tenant_holidays (tenant_id, name, holiday_date, end_date, is_paid, notes)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''))
		RETURNING id, name, holiday_date::text, end_date::text, is_paid, notes`,
		p.ActiveTenant.ID, req.Name, date, endDate, isPaid, strings.TrimSpace(req.Notes),
	).Scan(&h.ID, &h.Name, &h.Date, &h.EndDate, &h.IsPaid, &h.Notes)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, h, nil)
}

func (a *API) handleDeleteHoliday(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM tenant_holidays WHERE tenant_id=$1 AND id=$2`,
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

// ---------------------------------------------------------------------------
// Leave types and worker leave records
// ---------------------------------------------------------------------------

type leaveType struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	IsPaid      bool   `json:"is_paid"`
	AnnualQuota string `json:"annual_quota"`
	Status      string `json:"status"`
}

func (a *API) ensureDefaultLeaveTypes(r *http.Request, tenantID string) error {
	var count int
	if err := a.pool.QueryRow(r.Context(), `SELECT count(*) FROM tenant_leave_types WHERE tenant_id=$1`, tenantID).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	_, err := a.pool.Exec(r.Context(), `
		INSERT INTO tenant_leave_types (tenant_id, code, name, is_paid, annual_quota)
		VALUES ($1,'casual','Casual Leave',false,12), ($1,'paid','Paid Leave',true,15)
		ON CONFLICT (tenant_id, code) DO NOTHING`, tenantID)
	return err
}

func (a *API) handleListLeaveTypes(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	_ = a.ensureDefaultLeaveTypes(r, p.ActiveTenant.ID)
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name, is_paid, annual_quota::text, status
		FROM tenant_leave_types WHERE tenant_id=$1 ORDER BY name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []leaveType{}
	for rows.Next() {
		var t leaveType
		if err := rows.Scan(&t.ID, &t.Code, &t.Name, &t.IsPaid, &t.AnnualQuota, &t.Status); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, t)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateLeaveType(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		Code        string `json:"code"`
		Name        string `json:"name"`
		IsPaid      *bool  `json:"is_paid"`
		AnnualQuota string `json:"annual_quota"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Code = strings.ToLower(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Code == "" || req.Name == "" {
		a.fail(w, r, invalid("code", "REQUIRED", "Leave type code and name are required."))
		return
	}
	quota := decimal.Zero
	if strings.TrimSpace(req.AnnualQuota) != "" {
		var err error
		quota, err = parseDecimal(req.AnnualQuota, "annual_quota", decimal.Zero, decimal.NewFromInt(365), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	isPaid := true
	if req.IsPaid != nil {
		isPaid = *req.IsPaid
	}
	var t leaveType
	err := a.pool.QueryRow(r.Context(), `
		INSERT INTO tenant_leave_types (tenant_id, code, name, is_paid, annual_quota)
		VALUES ($1,$2,$3,$4,$5)
		RETURNING id, code, name, is_paid, annual_quota::text, status`,
		p.ActiveTenant.ID, req.Code, req.Name, isPaid, quota.StringFixed(1),
	).Scan(&t.ID, &t.Code, &t.Name, &t.IsPaid, &t.AnnualQuota, &t.Status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, t, nil)
}

func (a *API) handleDeleteLeaveType(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM tenant_leave_types WHERE tenant_id=$1 AND id=$2`,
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

type workerLeave struct {
	ID            string    `json:"id"`
	WorkerID      string    `json:"worker_id"`
	WorkerName    string    `json:"worker_name"`
	LeaveTypeID   string    `json:"leave_type_id"`
	LeaveTypeName string    `json:"leave_type_name"`
	IsPaid        bool      `json:"is_paid"`
	StartDate     string    `json:"start_date"`
	EndDate       string    `json:"end_date"`
	Days          string    `json:"days"`
	Status        string    `json:"status"`
	Reason        *string   `json:"reason,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

func (a *API) handleListWorkerLeaves(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	workerID := strings.TrimSpace(r.URL.Query().Get("worker_id"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.worker_id, w.name, l.leave_type_id, t.name, t.is_paid,
		       l.start_date::text, l.end_date::text, l.days::text, l.status, l.reason, l.created_at
		FROM worker_leaves l
		JOIN workers w ON w.tenant_id=l.tenant_id AND w.id=l.worker_id
		JOIN tenant_leave_types t ON t.tenant_id=l.tenant_id AND t.id=l.leave_type_id
		WHERE l.tenant_id=$1 AND ($2='' OR l.worker_id=NULLIF($2,'')::uuid)
		ORDER BY l.start_date DESC`, p.ActiveTenant.ID, workerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []workerLeave{}
	for rows.Next() {
		var l workerLeave
		if err := rows.Scan(&l.ID, &l.WorkerID, &l.WorkerName, &l.LeaveTypeID, &l.LeaveTypeName,
			&l.IsPaid, &l.StartDate, &l.EndDate, &l.Days, &l.Status, &l.Reason, &l.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, l)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateWorkerLeave(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	if !p.Can("workforce.manage") && !p.Can("settings.manage") {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
		return
	}
	var req struct {
		WorkerID    string `json:"worker_id"`
		LeaveTypeID string `json:"leave_type_id"`
		StartDate   string `json:"start_date"`
		EndDate     string `json:"end_date"`
		Reason      string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	start, err := parseDate(req.StartDate, "start_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	end, err := parseDate(req.EndDate, "end_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if end.Before(start) {
		a.fail(w, r, invalid("end_date", "DATE_ORDER", "End date must not precede the start date."))
		return
	}
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM workers WHERE tenant_id=$1 AND id=$2)
		   AND EXISTS(SELECT 1 FROM tenant_leave_types WHERE tenant_id=$1 AND id=$3 AND status='active')`,
		p.ActiveTenant.ID, req.WorkerID, req.LeaveTypeID).Scan(&exists); err != nil || !exists {
		a.fail(w, r, invalid("worker_id", "NOT_FOUND", "Worker or leave type was not found."))
		return
	}
	days := decimal.NewFromInt(int64(end.Sub(start).Hours()/24 + 1))
	var l workerLeave
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO worker_leaves (tenant_id, worker_id, leave_type_id, start_date, end_date, days, reason)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''))
		RETURNING id, worker_id, leave_type_id, start_date::text, end_date::text, days::text, status, reason, created_at`,
		p.ActiveTenant.ID, req.WorkerID, req.LeaveTypeID, start, end, days.String(), strings.TrimSpace(req.Reason),
	).Scan(&l.ID, &l.WorkerID, &l.LeaveTypeID, &l.StartDate, &l.EndDate, &l.Days, &l.Status, &l.Reason, &l.CreatedAt)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	_ = a.pool.QueryRow(r.Context(), `SELECT name FROM workers WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, l.WorkerID).Scan(&l.WorkerName)
	_ = a.pool.QueryRow(r.Context(), `SELECT name, is_paid FROM tenant_leave_types WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, l.LeaveTypeID).Scan(&l.LeaveTypeName, &l.IsPaid)
	writeData(w, http.StatusCreated, l, nil)
}

func (a *API) handleUpdateWorkerLeave(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	if !p.Can("workforce.manage") && !p.Can("settings.manage") {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	switch req.Status {
	case "pending", "approved", "rejected", "cancelled":
	default:
		a.fail(w, r, invalid("status", "INVALID", "Status must be pending, approved, rejected or cancelled."))
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE worker_leaves SET status=$3::varchar, updated_at=now(),
		       approved_by=CASE WHEN $3::varchar='approved' THEN $4 ELSE approved_by END
		WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id, req.Status, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": req.Status}, nil)
}

func (a *API) handleDeleteWorkerLeave(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	if !p.Can("workforce.manage") && !p.Can("settings.manage") {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM worker_leaves WHERE tenant_id=$1 AND id=$2`,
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
