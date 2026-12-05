package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (a *API) handleWorkerAttendance(w http.ResponseWriter, r *http.Request) {
	tenantID, workerID, _, ok := a.requireWorker(w, r)
	if !ok {
		return
	}
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	if from == "" {
		from = time.Now().AddDate(0, 0, -90).Format("2006-01-02")
	}
	if to == "" {
		to = time.Now().Format("2006-01-02")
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
	if toDate.Before(fromDate) || toDate.Sub(fromDate) > 366*24*time.Hour {
		a.fail(w, r, invalid("to", "OUT_OF_RANGE", "Range must be at most 366 days."))
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT attendance_date::text, COALESCE(shift,''), status, hours::text, overtime_hours::text,
		       COALESCE(notes,'')
		FROM worker_attendance WHERE tenant_id=$1 AND worker_id=$2
		  AND attendance_date BETWEEN $3 AND $4 ORDER BY attendance_date DESC`,
		tenantID, workerID, from, to)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	var totalHours, totalOvertime float64
	for rows.Next() {
		var date, shift, status, hours, overtime, notes string
		if err := rows.Scan(&date, &shift, &status, &hours, &overtime, &notes); err != nil {
			a.fail(w, r, err)
			return
		}
		hoursValue, _ := strconv.ParseFloat(hours, 64)
		overtimeValue, _ := strconv.ParseFloat(overtime, 64)
		totalHours += hoursValue
		totalOvertime += overtimeValue
		out = append(out, map[string]any{"attendance_date": date, "shift": shift, "status": status,
			"hours": hours, "overtime_hours": overtime, "notes": notes})
	}
	writeData(w, http.StatusOK, out, map[string]any{"from": from, "to": to,
		"total_hours": totalHours, "total_overtime_hours": totalOvertime})
}

func (a *API) handleWorkerPayslips(w http.ResponseWriter, r *http.Request) {
	tenantID, workerID, _, ok := a.requireWorker(w, r)
	if !ok {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.run_id, r.period_start::text, r.period_end::text, r.status,
		       l.amount::text, l.base_amount::text, l.bonus::text, l.deductions::text,
		       l.advance_recovery::text, l.arrears::text, l.paid_days::text,
		       l.hours::text, l.overtime_hours::text, COALESCE(l.notes,'')
		FROM payroll_lines l
		JOIN payroll_runs r ON r.tenant_id=l.tenant_id AND r.id=l.run_id
		WHERE l.tenant_id=$1 AND l.worker_id=$2
		ORDER BY r.period_end DESC LIMIT 24`, tenantID, workerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, runID, periodStart, periodEnd, status, amount, base, bonus, deductions string
		var advance, arrears, paidDays, hours, overtime, notes string
		if err := rows.Scan(&id, &runID, &periodStart, &periodEnd, &status, &amount, &base, &bonus,
			&deductions, &advance, &arrears, &paidDays, &hours, &overtime, &notes); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "run_id": runID, "period_start": periodStart,
			"period_end": periodEnd, "status": status, "amount": amount, "base_amount": base,
			"bonus": bonus, "deductions": deductions, "advance_recovery": advance,
			"arrears": arrears, "paid_days": paidDays, "hours": hours,
			"overtime_hours": overtime, "notes": notes})
	}
	writeData(w, http.StatusOK, out, nil)
}
