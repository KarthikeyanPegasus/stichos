package httpapi

import (
	"net/http"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

type anomalyMetric struct {
	Key           string  `json:"key"`
	Label         string  `json:"label"`
	Unit          string  `json:"unit"`
	Current       string  `json:"current"`
	Baseline      string  `json:"baseline"`
	ChangePercent float64 `json:"change_percent"`
	Direction     string  `json:"direction"`
	Severity      string  `json:"severity"`
}

func anomalySeverity(change float64) string {
	abs := change
	if abs < 0 {
		abs = -abs
	}
	switch {
	case abs >= 50:
		return "alert"
	case abs >= 25:
		return "watch"
	default:
		return "normal"
	}
}

func (a *API) handleAnomalyReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	start, err := time.Parse("2006-01-02", rg.From)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	end, err := time.Parse("2006-01-02", rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	days := int(end.Sub(start).Hours()/24) + 1
	if days < 1 {
		days = 1
	}
	prevEnd := start.AddDate(0, 0, -1)
	prevStart := prevEnd.AddDate(0, 0, -(days - 1))
	tenantID := p.ActiveTenant.ID

	scalar := func(query string, from, to time.Time) decimal.Decimal {
		var raw string
		if err := a.pool.QueryRow(r.Context(), query, tenantID,
			from.Format("2006-01-02"), to.Format("2006-01-02")).Scan(&raw); err != nil {
			return decimal.Zero
		}
		return decimal.RequireFromString(raw)
	}
	type definition struct {
		key, label, unit, query string
	}
	defs := []definition{
		{"order_revenue", "Order revenue", "currency", `SELECT COALESCE(sum(grand_total),0)::text FROM sales_orders
			WHERE tenant_id=$1 AND status NOT IN ('cancelled','closed') AND received_date BETWEEN $2 AND $3`},
		{"order_count", "Orders received", "count", `SELECT count(*)::text FROM sales_orders
			WHERE tenant_id=$1 AND status NOT IN ('cancelled','closed') AND received_date BETWEEN $2 AND $3`},
		{"average_order", "Average order value", "currency", `SELECT COALESCE(avg(grand_total),0)::text FROM sales_orders
			WHERE tenant_id=$1 AND status NOT IN ('cancelled','closed') AND received_date BETWEEN $2 AND $3`},
		{"invoiced", "Invoiced value", "currency", `SELECT COALESCE(sum(grand_total),0)::text FROM sales_invoices
			WHERE tenant_id=$1 AND status NOT IN ('draft','void') AND invoice_date BETWEEN $2 AND $3`},
		{"collections", "Collections", "currency", `SELECT COALESCE(sum(amount),0)::text FROM customer_receipts
			WHERE tenant_id=$1 AND status='posted' AND receipt_date BETWEEN $2 AND $3`},
		{"production_good", "Production output", "quantity", `SELECT COALESCE(sum(good_quantity),0)::text FROM production_entries
			WHERE tenant_id=$1 AND production_date BETWEEN $2 AND $3`},
		{"rejection_rate", "Rejection rate", "percent", `SELECT COALESCE(sum(reject_quantity) * 100.0 /
			NULLIF(sum(good_quantity + reject_quantity + rework_quantity),0), 0)::text FROM production_entries
			WHERE tenant_id=$1 AND production_date BETWEEN $2 AND $3`},
		{"expenses", "Expenses", "currency", `SELECT COALESCE(sum(amount + tax_amount),0)::text FROM expenses
			WHERE tenant_id=$1 AND status IN ('approved','posted') AND expense_date BETWEEN $2 AND $3`},
	}
	metrics := []anomalyMetric{}
	for _, def := range defs {
		current := scalar(def.query, start, end)
		baseline := scalar(def.query, prevStart, prevEnd)
		change := 0.0
		switch {
		case baseline.IsZero() && current.IsZero():
			change = 0
		case baseline.IsZero():
			change = 100
		default:
			value, _ := current.Sub(baseline).Div(baseline).Mul(decimal.NewFromInt(100)).Float64()
			change = value
		}
		direction := "flat"
		if change > 0.01 {
			direction = "up"
		} else if change < -0.01 {
			direction = "down"
		}
		metrics = append(metrics, anomalyMetric{
			Key: def.key, Label: def.label, Unit: def.unit,
			Current: current.StringFixed(2), Baseline: baseline.StringFixed(2),
			ChangePercent: change, Direction: direction, Severity: anomalySeverity(change),
		})
	}
	alerts := 0
	for _, metric := range metrics {
		if metric.Severity == "alert" {
			alerts++
		}
	}
	writeData(w, http.StatusOK, map[string]any{
		"from": rg.From, "to": rg.To,
		"baseline_from": prevStart.Format("2006-01-02"), "baseline_to": prevEnd.Format("2006-01-02"),
		"metrics": metrics, "alerts": alerts,
	}, nil)
}
