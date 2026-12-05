package httpapi

import (
	"net/http"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleCashFlowReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	inflow := map[string]decimal.Decimal{}
	outflow := map[string]decimal.Decimal{}
	add := func(bucket map[string]decimal.Decimal, date, amount string) {
		value := decimal.RequireFromString(amount)
		bucket[date] = bucket[date].Add(value)
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT due_date::text, COALESCE(sum(grand_total + debit_total - credit_total - amount_paid),0)::text
		FROM sales_invoices
		WHERE tenant_id=$1 AND status IN ('issued','partially_paid')
		  AND due_date BETWEEN $2 AND $3
		GROUP BY due_date`, tenantID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for rows.Next() {
		var date, amount string
		if err := rows.Scan(&date, &amount); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		add(inflow, date, amount)
	}
	rows.Close()

	rows, err = a.pool.Query(r.Context(), `
		SELECT due_date::text, COALESCE(sum(grand_total - amount_paid - tds_amount),0)::text
		FROM supplier_bills
		WHERE tenant_id=$1 AND status IN ('approved','partially_paid')
		  AND due_date BETWEEN $2 AND $3
		GROUP BY due_date`, tenantID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for rows.Next() {
		var date, amount string
		if err := rows.Scan(&date, &amount); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		add(outflow, date, amount)
	}
	rows.Close()

	rows, err = a.pool.Query(r.Context(), `
		SELECT period_end::text, COALESCE(sum(total_amount),0)::text FROM payroll_runs
		WHERE tenant_id=$1 AND status='posted' AND period_end BETWEEN $2 AND $3
		GROUP BY period_end`, tenantID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for rows.Next() {
		var date, amount string
		if err := rows.Scan(&date, &amount); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		add(outflow, date, amount)
	}
	rows.Close()

	rows, err = a.pool.Query(r.Context(), `
		SELECT expense_date::text, COALESCE(sum(amount + tax_amount),0)::text FROM expenses
		WHERE tenant_id=$1 AND status IN ('approved','posted') AND expense_date BETWEEN $2 AND $3
		GROUP BY expense_date`, tenantID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for rows.Next() {
		var date, amount string
		if err := rows.Scan(&date, &amount); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		add(outflow, date, amount)
	}
	rows.Close()

	start, _ := time.Parse("2006-01-02", rg.From)
	end, _ := time.Parse("2006-01-02", rg.To)
	cumulative := decimal.Zero
	totalIn, totalOut := decimal.Zero, decimal.Zero
	out := []map[string]any{}
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		date := day.Format("2006-01-02")
		in := inflow[date]
		amountOut := outflow[date]
		net := in.Sub(amountOut)
		cumulative = cumulative.Add(net)
		totalIn = totalIn.Add(in)
		totalOut = totalOut.Add(amountOut)
		out = append(out, map[string]any{
			"date": date, "inflow": in.StringFixed(2), "outflow": amountOut.StringFixed(2),
			"net": net.StringFixed(2), "cumulative": cumulative.StringFixed(2),
			"has_entries": !in.IsZero() || !amountOut.IsZero(),
		})
	}
	writeData(w, http.StatusOK, map[string]any{
		"from": rg.From, "to": rg.To, "opening_balance": "0.00",
		"rows": out,
		"totals": map[string]string{
			"inflow": totalIn.StringFixed(2), "outflow": totalOut.StringFixed(2),
			"net": totalIn.Sub(totalOut).StringFixed(2), "closing_balance": cumulative.StringFixed(2),
		},
	}, nil)
}
