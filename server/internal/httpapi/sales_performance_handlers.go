package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListSalesBudgets(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, month_start::text, amount::text, COALESCE(notes,''), created_at
		FROM sales_budgets WHERE tenant_id=$1 ORDER BY month_start DESC LIMIT 36`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, month, amount, notes string
		var createdAt time.Time
		if err := rows.Scan(&id, &month, &amount, &notes, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "month_start": month, "amount": amount,
			"notes": notes, "created_at": createdAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleUpsertSalesBudget(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.export") {
		return
	}
	var req struct {
		Month  string `json:"month"`
		Amount string `json:"amount"`
		Notes  string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Month = strings.TrimSpace(req.Month)
	month, err := time.Parse("2006-01", req.Month)
	if err != nil {
		month, err = parseDate(req.Month, "month")
		if err != nil {
			a.fail(w, r, invalid("month", "INVALID", "Month must be YYYY-MM."))
			return
		}
	}
	amount, err := parseDecimal(req.Amount, "amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var id string
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO sales_budgets (tenant_id, month_start, amount, notes, created_by)
		VALUES ($1,$2,$3,NULLIF($4,''),$5)
		ON CONFLICT (tenant_id, month_start)
		DO UPDATE SET amount=EXCLUDED.amount, notes=EXCLUDED.notes, updated_at=now()
		RETURNING id`, p.ActiveTenant.ID, month.Format("2006-01-02"), amount.StringFixed(4),
		req.Notes, p.User.ID).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleDeleteSalesBudget(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.export") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM sales_budgets WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id)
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

func (a *API) handleSalesPerformance(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	start, _ := time.Parse("2006-01-02", rg.From)
	end, _ := time.Parse("2006-01-02", rg.To)
	start = time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC)
	type monthRow struct {
		Month, Actual, Budget, Target, Variance, TargetVariance, Forecast string
	}
	rows := []monthRow{}
	actuals := []decimal.Decimal{}
	now := time.Now()
	tenantID := p.ActiveTenant.ID
	for month := start; !month.After(end); month = month.AddDate(0, 1, 0) {
		monthEnd := month.AddDate(0, 1, -1)
		var actual, budget, target string
		if err := a.pool.QueryRow(r.Context(), `
			SELECT COALESCE(sum(grand_total),0)::text FROM sales_orders
			WHERE tenant_id=$1 AND status NOT IN ('cancelled','closed')
			  AND received_date BETWEEN $2 AND $3`, tenantID, month.Format("2006-01-02"), monthEnd.Format("2006-01-02")).
			Scan(&actual); err != nil {
			a.fail(w, r, err)
			return
		}
		_ = a.pool.QueryRow(r.Context(), `
			SELECT amount::text FROM sales_budgets WHERE tenant_id=$1 AND month_start=$2`,
			tenantID, month.Format("2006-01-02")).Scan(&budget)
		if budget == "" {
			budget = "0"
		}
		_ = a.pool.QueryRow(r.Context(), `
			SELECT COALESCE(sum(target_amount),0)::text FROM sales_targets
			WHERE tenant_id=$1 AND status='active'
			  AND period_start <= $3 AND period_end >= $2`,
			tenantID, month.Format("2006-01-02"), monthEnd.Format("2006-01-02")).Scan(&target)
		actualValue := decimal.RequireFromString(actual)
		budgetValue := decimal.RequireFromString(budget)
		targetValue := decimal.RequireFromString(target)
		actuals = append(actuals, actualValue)
		rows = append(rows, monthRow{
			Month:  month.Format("2006-01"),
			Actual: actualValue.StringFixed(2), Budget: budgetValue.StringFixed(2),
			Target:         targetValue.StringFixed(2),
			Variance:       actualValue.Sub(budgetValue).StringFixed(2),
			TargetVariance: actualValue.Sub(targetValue).StringFixed(2),
		})
	}
	for i := range rows {
		month, _ := time.Parse("2006-01", rows[i].Month)
		monthEnd := month.AddDate(0, 1, 0).AddDate(0, 0, -1)
		actual := actuals[i]
		switch {
		case monthEnd.Before(now):
			// Completed month: actual is the forecast.
		case month.After(now):
			trailing := decimal.Zero
			count := 0
			for j := i - 1; j >= 0 && count < 3; j-- {
				trailing = trailing.Add(actuals[j])
				count++
			}
			if count > 0 {
				actual = trailing.Div(decimal.NewFromInt(int64(count))).Round(2)
			} else {
				actual = decimal.Zero
			}
		default:
			daysElapsed := now.Day()
			if daysElapsed < 1 {
				daysElapsed = 1
			}
			daysInMonth := monthEnd.Day()
			actual = actual.Div(decimal.NewFromInt(int64(daysElapsed))).
				Mul(decimal.NewFromInt(int64(daysInMonth))).Round(2)
		}
		rows[i].Forecast = actual.StringFixed(2)
	}
	writeData(w, http.StatusOK, map[string]any{
		"from": rg.From, "to": rg.To, "rows": rows,
	}, nil)
}
