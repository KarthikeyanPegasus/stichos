package httpapi

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

type payrollRun struct {
	ID          string        `json:"id"`
	PeriodStart string        `json:"period_start"`
	PeriodEnd   string        `json:"period_end"`
	Status      string        `json:"status"`
	TotalAmount string        `json:"total_amount"`
	CreatedAt   time.Time     `json:"created_at"`
	ApprovedAt  *time.Time    `json:"approved_at,omitempty"`
	PostedAt    *time.Time    `json:"posted_at,omitempty"`
	Lines       []payrollLine `json:"lines,omitempty"`
}

type payrollLine struct {
	ID              string  `json:"id"`
	WorkerID        string  `json:"worker_id"`
	WorkerCode      string  `json:"worker_code"`
	WorkerName      string  `json:"worker_name"`
	WageType        string  `json:"wage_type"`
	Rate            string  `json:"rate"`
	PaidDays        string  `json:"paid_days"`
	Hours           string  `json:"hours"`
	OvertimeHours   string  `json:"overtime_hours"`
	PieceQuantity   string  `json:"piece_quantity"`
	BaseAmount      string  `json:"base_amount"`
	Bonus           string  `json:"bonus"`
	Deductions      string  `json:"deductions"`
	Arrears         string  `json:"arrears"`
	AdvanceRecovery string  `json:"advance_recovery"`
	LoanRepayment   string  `json:"loan_repayment"`
	Amount          string  `json:"amount"`
	Notes           *string `json:"notes,omitempty"`
}

func (a *API) handleCreatePayrollRun(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	var req struct {
		PeriodStart string `json:"period_start"`
		PeriodEnd   string `json:"period_end"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	start, err := parseDate(req.PeriodStart, "period_start")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	end, err := parseDate(req.PeriodEnd, "period_end")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if end.Before(start) {
		a.fail(w, r, invalid("period_end", "DATE_ORDER", "Period end must not precede period start."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var overlapping bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM payroll_runs WHERE tenant_id=$1
		  AND status <> 'cancelled' AND period_start <= $3 AND period_end >= $2)`,
		tenantID, start, end).Scan(&overlapping); err != nil {
		a.fail(w, r, err)
		return
	}
	if overlapping {
		writeError(w, r, http.StatusConflict, "PAYROLL_EXISTS", "A non-cancelled payroll run already covers this period.")
		return
	}
	daysInPeriod := int(end.Sub(start).Hours()/24) + 1
	if daysInPeriod < 1 {
		daysInPeriod = 1
	}

	type line struct {
		workerID, name, wageType, amount, rate, days, hours, overtime, piece string
	}
	var lines []line
	total := decimal.Zero
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, name, wage_type, rate::text FROM workers
		WHERE tenant_id=$1 AND status='active' ORDER BY name`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	type workerRec struct {
		id, name, wageType, rate string
	}
	var workers []workerRec
	for rows.Next() {
		var wr workerRec
		if err := rows.Scan(&wr.id, &wr.name, &wr.wageType, &wr.rate); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		workers = append(workers, wr)
	}
	rows.Close()

	for _, worker := range workers {
		var paidDays, hours, overtime, piece decimal.Decimal
		if err := a.pool.QueryRow(r.Context(), `
			SELECT COALESCE(sum(CASE status WHEN 'present' THEN 1 WHEN 'half_day' THEN 0.5 ELSE 0 END),0),
			       COALESCE(sum(hours),0), COALESCE(sum(overtime_hours),0)
			FROM worker_attendance
			WHERE tenant_id=$1 AND worker_id=$2 AND attendance_date BETWEEN $3 AND $4`,
			tenantID, worker.id, start, end).Scan(&paidDays, &hours, &overtime); err != nil {
			a.fail(w, r, err)
			return
		}
		if err := a.pool.QueryRow(r.Context(), `
			SELECT COALESCE(sum(good_quantity),0) FROM production_entries
			WHERE tenant_id=$1 AND worker_id=$2 AND production_date BETWEEN $3 AND $4`,
			tenantID, worker.id, start, end).Scan(&piece); err != nil {
			a.fail(w, r, err)
			return
		}
		rate := decimal.RequireFromString(worker.rate)
		amount := decimal.Zero
		switch worker.wageType {
		case "daily":
			amount = rate.Mul(paidDays)
		case "hourly":
			amount = rate.Mul(hours).Add(rate.Mul(overtime).Mul(decimal.NewFromFloat(1.5)))
		case "piece_rate":
			amount = rate.Mul(piece)
		default:
			amount = rate.Mul(paidDays).Div(decimal.NewFromInt(int64(daysInPeriod)))
		}
		amount = amount.Round(2)
		total = total.Add(amount)
		lines = append(lines, line{worker.id, worker.name, worker.wageType, amount.StringFixed(2),
			rate.StringFixed(4), paidDays.String(), hours.String(), overtime.String(), piece.String()})
	}

	var runID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO payroll_runs (tenant_id, period_start, period_end, status, total_amount, created_by)
			VALUES ($1,$2,$3,'draft',$4,$5) RETURNING id`,
			tenantID, start, end, total.StringFixed(4), p.User.ID).Scan(&runID); err != nil {
			return err
		}
		for _, l := range lines {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO payroll_lines
					(tenant_id, run_id, worker_id, worker_name, wage_type, rate, paid_days, hours,
					 overtime_hours, piece_quantity, base_amount, amount)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$11)`,
				tenantID, runID, l.workerID, l.name, l.wageType, l.rate, l.days,
				l.hours, l.overtime, l.piece, l.amount); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "payroll.created", EntityType: "payroll_run", EntityID: &runID,
			After:         map[string]any{"total": total.StringFixed(2), "workers": len(lines)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.respondPayrollRun(w, r, tenantID, runID, http.StatusCreated)
}

func (a *API) handleListPayrollRuns(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, period_start::text, period_end::text, status, total_amount::text,
		       created_at, approved_at, posted_at
		FROM payroll_runs WHERE tenant_id=$1 ORDER BY period_start DESC LIMIT 50`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []payrollRun{}
	for rows.Next() {
		var run payrollRun
		if err := rows.Scan(&run.ID, &run.PeriodStart, &run.PeriodEnd, &run.Status, &run.TotalAmount,
			&run.CreatedAt, &run.ApprovedAt, &run.PostedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, run)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) loadPayrollRun(r *http.Request, tenantID, id string) (payrollRun, error) {
	var run payrollRun
	if err := a.pool.QueryRow(r.Context(), `
		SELECT id, period_start::text, period_end::text, status, total_amount::text,
		       created_at, approved_at, posted_at
		FROM payroll_runs WHERE tenant_id=$1 AND id=$2`, tenantID, id).
		Scan(&run.ID, &run.PeriodStart, &run.PeriodEnd, &run.Status, &run.TotalAmount,
			&run.CreatedAt, &run.ApprovedAt, &run.PostedAt); err != nil {
		return run, err
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.worker_id, w.worker_code, l.worker_name, l.wage_type, l.rate::text,
		       l.paid_days::text, l.hours::text, l.overtime_hours::text, l.piece_quantity::text,
		       l.base_amount::text, l.bonus::text, l.deductions::text, l.arrears::text,
		       l.advance_recovery::text, l.loan_repayment::text, l.amount::text, l.notes
		FROM payroll_lines l
		JOIN workers w ON w.tenant_id=l.tenant_id AND w.id=l.worker_id
		WHERE l.tenant_id=$1 AND l.run_id=$2 ORDER BY l.worker_name`, tenantID, id)
	if err != nil {
		return run, err
	}
	defer rows.Close()
	for rows.Next() {
		var l payrollLine
		if err := rows.Scan(&l.ID, &l.WorkerID, &l.WorkerCode, &l.WorkerName, &l.WageType, &l.Rate,
			&l.PaidDays, &l.Hours, &l.OvertimeHours, &l.PieceQuantity, &l.BaseAmount, &l.Bonus,
			&l.Deductions, &l.Arrears, &l.AdvanceRecovery, &l.LoanRepayment, &l.Amount, &l.Notes); err != nil {
			return run, err
		}
		run.Lines = append(run.Lines, l)
	}
	return run, rows.Err()
}

func (a *API) handleGetPayrollRun(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	run, err := a.loadPayrollRun(r, p.ActiveTenant.ID, id)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, run, nil)
}

func (a *API) handlePayrollAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	action := r.PathValue("action")
	var current string
	if err := a.pool.QueryRow(r.Context(), `SELECT status FROM payroll_runs WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id).Scan(&current); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	next := ""
	switch action {
	case "approve":
		if current == "draft" {
			next = "approved"
		}
	case "post":
		if current == "approved" {
			next = "posted"
		}
	case "cancel":
		if current == "draft" || current == "approved" {
			next = "cancelled"
		}
	}
	if next == "" {
		a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Payroll run cannot move to "+action+" from "+current+"."))
		return
	}
	set := "status=$3, updated_at=now()"
	args := []any{p.ActiveTenant.ID, id, next}
	if next == "approved" {
		set += ", approved_by=$4, approved_at=now()"
		args = append(args, p.User.ID)
	}
	if next == "posted" {
		set += ", posted_at=now()"
	}
	if _, err := a.pool.Exec(r.Context(), `UPDATE payroll_runs SET `+set+` WHERE tenant_id=$1 AND id=$2`, args...); err != nil {
		a.fail(w, r, err)
		return
	}
	a.respondPayrollRun(w, r, p.ActiveTenant.ID, id, http.StatusOK)
}

func (a *API) respondPayrollRun(w http.ResponseWriter, r *http.Request, tenantID, id string, status int) {
	run, err := a.loadPayrollRun(r, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, status, run, nil)
}

func (a *API) handlePayrollExport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	run, err := a.loadPayrollRun(r, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	buffer := &bytes.Buffer{}
	writer := csv.NewWriter(buffer)
	_ = writer.Write([]string{"period_start", "period_end", "worker_code", "worker_name", "wage_type",
		"paid_days", "hours", "overtime_hours", "piece_quantity", "gross_wage",
		"employee_pf", "employee_esi", "professional_tax", "total_deductions", "net_pay"})
	for _, line := range run.Lines {
		gross := decimal.RequireFromString(line.Amount)
		pf := gross.Mul(decimal.NewFromFloat(0.12)).Round(2)
		esi := decimal.Zero
		if gross.LessThanOrEqual(decimal.NewFromInt(21000)) {
			esi = gross.Mul(decimal.NewFromFloat(0.0075)).Round(2)
		}
		pt := decimal.Zero
		if gross.GreaterThan(decimal.NewFromInt(15000)) {
			pt = decimal.NewFromInt(200)
		}
		deductions := pf.Add(esi).Add(pt)
		net := gross.Sub(deductions)
		_ = writer.Write([]string{run.PeriodStart, run.PeriodEnd, line.WorkerCode, line.WorkerName,
			line.WageType, line.PaidDays, line.Hours, line.OvertimeHours, line.PieceQuantity,
			gross.StringFixed(2), pf.StringFixed(2), esi.StringFixed(2), pt.StringFixed(2),
			deductions.StringFixed(2), net.StringFixed(2)})
	}
	writer.Flush()
	filename := fmt.Sprintf("payroll-%s-%s.csv", run.PeriodStart, run.PeriodEnd)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	_, _ = w.Write(buffer.Bytes())
}
