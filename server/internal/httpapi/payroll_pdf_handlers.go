package httpapi

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handlePayslipPDF(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var workerID, workerName, wageType, rate, paidDays, hours, overtime, piece, amount, notes string
	var baseAmount, bonus, deductions, arrears, advanceRecovery, loanRepayment string
	var periodStart, periodEnd, status, workerCode, employmentType string
	err := a.pool.QueryRow(r.Context(), `
		SELECT l.worker_id::text, l.worker_name, l.wage_type, l.rate::text, l.paid_days::text,
		       l.hours::text, l.overtime_hours::text, l.piece_quantity::text, l.amount::text,
		       COALESCE(l.notes,''), l.base_amount::text, l.bonus::text, l.deductions::text,
		       l.arrears::text, l.advance_recovery::text, l.loan_repayment::text,
		       r.period_start::text, r.period_end::text, r.status,
		       COALESCE(w.worker_code,''), COALESCE(w.employment_type,'')
		FROM payroll_lines l
		JOIN payroll_runs r ON r.tenant_id=l.tenant_id AND r.id=l.run_id
		LEFT JOIN workers w ON w.tenant_id=l.tenant_id AND w.id=l.worker_id
		WHERE l.tenant_id=$1 AND l.id=$2`, p.ActiveTenant.ID, id).
		Scan(&workerID, &workerName, &wageType, &rate, &paidDays, &hours, &overtime, &piece,
			&amount, &notes, &baseAmount, &bonus, &deductions, &arrears, &advanceRecovery,
			&loanRepayment, &periodStart, &periodEnd, &status, &workerCode, &employmentType)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	b := a.pdfBusiness(r, p.ActiveTenant.ID)
	pdf := newDocumentPDF()
	pdfHeader(pdf, b, "PAYSLIP", periodStart+" to "+periodEnd)
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(90, 5, "Worker: "+workerName, "", 0, "L", false, 0, "")
	pdf.CellFormat(90, 5, "Code: "+workerCode, "", 1, "R", false, 0, "")
	pdf.CellFormat(90, 5, "Employment: "+employmentType, "", 0, "L", false, 0, "")
	pdf.CellFormat(90, 5, "Payroll status: "+status, "", 1, "R", false, 0, "")
	pdf.Ln(4)

	widths := []float64{80, 100}
	pdfTableHeader(pdf, []string{"Component", "Amount / value"}, widths)
	row := func(label, value string) {
		pdf.CellFormat(widths[0], 6, label, "B", 0, "L", false, 0, "")
		pdf.CellFormat(widths[1], 6, value, "B", 1, "R", false, 0, "")
	}
	row("Wage type", wageType)
	row("Rate", pdfMoney(rate))
	row("Paid days", paidDays)
	row("Hours worked", hours)
	row("Overtime hours", overtime)
	row("Piece quantity", piece)
	row("Base wages", pdfMoney(baseAmount))
	row("Bonus", pdfMoney(bonus))
	row("Arrears", pdfMoney(arrears))
	row("Deductions", "-"+pdfMoney(deductions))
	row("Advance recovery", "-"+pdfMoney(advanceRecovery))
	row("Loan repayment", "-"+pdfMoney(loanRepayment))
	row("Notes", notes)
	pdf.Ln(4)
	pdf.SetFont("Helvetica", "B", 11)
	pdf.CellFormat(148, 8, "Net payable", "", 0, "R", false, 0, "")
	pdf.CellFormat(32, 8, pdfMoney(amount), "", 1, "R", false, 0, "")
	pdf.SetFont("Helvetica", "", 8)
	pdf.SetTextColor(100, 110, 120)
	pdf.Ln(6)
	pdf.MultiCell(0, 4, "This payslip is generated from recorded attendance, production and payroll adjustments. Statutory contributions are not yet modelled.", "", "L", false)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="payslip-%s-%s.pdf"`,
		strings.ReplaceAll(workerName, " ", "-"), periodStart))
	if err := pdf.Output(w); err != nil {
		a.fail(w, r, err)
	}
}

func (a *API) handleWorkerStatementPDF(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var name, code, employmentType, phone string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT name, worker_code, employment_type, COALESCE(phone,'') FROM workers
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id).Scan(&name, &code, &employmentType, &phone); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT r.period_start::text, r.period_end::text, l.wage_type, l.paid_days::text,
		       l.hours::text, l.overtime_hours::text, l.amount::text, l.amount::text
		FROM payroll_lines l JOIN payroll_runs r ON r.tenant_id=l.tenant_id AND r.id=l.run_id
		WHERE l.tenant_id=$1 AND l.worker_id=$2 ORDER BY r.period_start`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	type statementLine struct{ start, end, wageType, days, hours, overtime, amount string }
	lines := []statementLine{}
	total := decimal.Zero
	for rows.Next() {
		var line statementLine
		var ignored string
		if err := rows.Scan(&line.start, &line.end, &line.wageType, &line.days, &line.hours,
			&line.overtime, &line.amount, &ignored); err != nil {
			a.fail(w, r, err)
			return
		}
		value, _ := decimal.NewFromString(line.amount)
		total = total.Add(value)
		lines = append(lines, line)
	}
	b := a.pdfBusiness(r, p.ActiveTenant.ID)
	pdf := newDocumentPDF()
	pdfHeader(pdf, b, "EMPLOYEE STATEMENT", code)
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(90, 5, "Worker: "+name, "", 0, "L", false, 0, "")
	pdf.CellFormat(90, 5, "Employment: "+employmentType, "", 1, "R", false, 0, "")
	if phone != "" {
		pdf.CellFormat(0, 5, "Phone: "+phone, "", 1, "L", false, 0, "")
	}
	pdf.Ln(4)
	widths := []float64{52, 34, 28, 24, 42}
	pdfTableHeader(pdf, []string{"Period", "Wage type", "Days", "Hours", "Amount"}, widths)
	for _, line := range lines {
		values := []string{line.start + " → " + line.end, line.wageType, line.days, line.hours, pdfMoney(line.amount)}
		for i, value := range values {
			align := "L"
			if i >= 2 {
				align = "R"
			}
			pdf.CellFormat(widths[i], 6, value, "B", 0, align, false, 0, "")
		}
		pdf.Ln(-1)
	}
	pdf.Ln(4)
	pdf.SetFont("Helvetica", "B", 10)
	pdf.CellFormat(148, 7, "Total paid across runs", "", 0, "R", false, 0, "")
	pdf.CellFormat(32, 7, pdfMoney(total.StringFixed(2)), "", 1, "R", false, 0, "")
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="statement-%s.pdf"`, code))
	if err := pdf.Output(w); err != nil {
		a.fail(w, r, err)
	}
}
