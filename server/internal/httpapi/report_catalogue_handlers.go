package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

type reportRange struct {
	From string
	To   string
}

func parseReportRange(r *http.Request) (reportRange, error) {
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	if from == "" {
		from = time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	}
	if to == "" {
		to = time.Now().Format("2006-01-02")
	}
	if _, err := parseDate(from, "from"); err != nil {
		return reportRange{}, err
	}
	if _, err := parseDate(to, "to"); err != nil {
		return reportRange{}, err
	}
	if to < from {
		return reportRange{}, invalid("to", "DATE_ORDER", "To date must not precede from date.")
	}
	return reportRange{From: from, To: to}, nil
}

func (a *API) handleProductionReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	group := r.URL.Query().Get("group_by")
	var join, key, name string
	switch group {
	case "machine":
		join = "LEFT JOIN machines m ON m.tenant_id=pe.tenant_id AND m.id=pe.machine_id"
		key, name = "COALESCE(pe.machine_id::text,'')", "COALESCE(m.name,'Unassigned')"
	case "stage":
		join = "LEFT JOIN work_order_stages ws ON ws.tenant_id=pe.tenant_id AND ws.id=pe.work_order_stage_id"
		key, name = "COALESCE(pe.work_order_stage_id::text,'')", "COALESCE(ws.name,'Unassigned')"
	default:
		group = "worker"
		join = "LEFT JOIN workers wk ON wk.tenant_id=pe.tenant_id AND wk.id=pe.worker_id"
		key, name = "COALESCE(pe.worker_id::text,'')", "COALESCE(wk.name,'Unassigned')"
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT `+key+`, `+name+`,
		       COALESCE(sum(pe.good_quantity),0)::text, COALESCE(sum(pe.reject_quantity),0)::text,
		       COALESCE(sum(pe.rework_quantity),0)::text, COALESCE(sum(pe.hours_worked),0)::text,
		       count(*)
		FROM production_entries pe `+join+`
		WHERE pe.tenant_id=$1 AND pe.production_date BETWEEN $2 AND $3
		GROUP BY 1,2 ORDER BY 2`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, label, good, reject, rework, hours string
		var entries int
		if err := rows.Scan(&id, &label, &good, &reject, &rework, &hours, &entries); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "label": label, "good": good, "reject": reject,
			"rework": rework, "hours": hours, "entries": entries})
	}
	writeData(w, http.StatusOK, out, map[string]any{"from": rg.From, "to": rg.To, "group_by": group})
}

func (a *API) handleMaterialConsumptionReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT m.id, m.code, m.name, COALESCE(u.code,''),
		       COALESCE(sum(l.base_quantity),0)::text, COALESCE(sum(l.value),0)::text, count(*)
		FROM inventory_transaction_lines l
		JOIN inventory_transactions t ON t.tenant_id=l.tenant_id AND t.id=l.transaction_id
		JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		LEFT JOIN units_of_measure u ON u.tenant_id=m.tenant_id AND u.id=m.base_unit_id
		WHERE l.tenant_id=$1 AND t.transaction_type IN ('issue','production_consumption')
		  AND t.transaction_date BETWEEN $2 AND $3
		GROUP BY m.id,m.code,m.name,u.code ORDER BY m.name`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	total := decimal.Zero
	for rows.Next() {
		var id, code, name, unit, qty, value string
		var movements int
		if err := rows.Scan(&id, &code, &name, &unit, &qty, &value, &movements); err != nil {
			a.fail(w, r, err)
			return
		}
		if d, err := decimal.NewFromString(value); err == nil {
			total = total.Add(d)
		}
		out = append(out, map[string]any{"material_id": id, "code": code, "name": name, "unit": unit,
			"quantity": qty, "value": value, "movements": movements})
	}
	writeData(w, http.StatusOK, out, map[string]any{"from": rg.From, "to": rg.To, "total_value": moneyString(total)})
}

func (a *API) handleProcurementReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var poCount, grnCount, billCount int
	var poValue, grnValue, billOutstanding string
	err = a.pool.QueryRow(r.Context(), `
		SELECT
			(SELECT count(*) FROM purchase_orders WHERE tenant_id=$1 AND order_date BETWEEN $2 AND $3),
			(SELECT COALESCE(sum(grand_total),0)::text FROM purchase_orders WHERE tenant_id=$1 AND order_date BETWEEN $2 AND $3 AND status <> 'cancelled'),
			(SELECT count(*) FROM goods_receipts WHERE tenant_id=$1 AND received_date BETWEEN $2 AND $3),
			(SELECT COALESCE(sum(l.accepted_quantity * l.unit_cost),0)::text FROM goods_receipt_lines l
			   JOIN goods_receipts g ON g.tenant_id=l.tenant_id AND g.id=l.goods_receipt_id
			   WHERE l.tenant_id=$1 AND g.received_date BETWEEN $2 AND $3),
			(SELECT count(*) FROM supplier_bills WHERE tenant_id=$1 AND bill_date BETWEEN $2 AND $3),
			(SELECT COALESCE(sum(grand_total - credit_total - amount_paid),0)::text FROM supplier_bills
			   WHERE tenant_id=$1 AND status IN ('approved','partially_paid'))
	`, p.ActiveTenant.ID, rg.From, rg.To).Scan(&poCount, &poValue, &grnCount, &grnValue, &billCount, &billOutstanding)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT s.id, s.name, count(po.id), COALESCE(sum(po.grand_total),0)::text,
		       count(po.id) FILTER (WHERE po.status IN ('partially_received','received'))
		FROM suppliers s
		LEFT JOIN purchase_orders po ON po.tenant_id=s.tenant_id AND po.supplier_id=s.id
		    AND po.order_date BETWEEN $2 AND $3
		WHERE s.tenant_id=$1
		GROUP BY s.id,s.name HAVING count(po.id) > 0 ORDER BY s.name`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	suppliers := []map[string]any{}
	for rows.Next() {
		var id, name, value string
		var count, received int
		if err := rows.Scan(&id, &name, &count, &value, &received); err != nil {
			a.fail(w, r, err)
			return
		}
		suppliers = append(suppliers, map[string]any{"supplier_id": id, "supplier_name": name,
			"orders": count, "value": value, "received_orders": received})
	}
	writeData(w, http.StatusOK, map[string]any{
		"from": rg.From, "to": rg.To,
		"purchase_orders": map[string]any{"count": poCount, "value": poValue},
		"goods_receipts":  map[string]any{"count": grnCount, "value": grnValue},
		"supplier_bills":  map[string]any{"count": billCount, "outstanding": billOutstanding},
		"suppliers":       suppliers,
	}, nil)
}

func (a *API) handleQualityReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var inspections, passed, failed, held int
	var inspectedQty, passedQty, failedQty string
	err = a.pool.QueryRow(r.Context(), `
		SELECT count(*), count(*) FILTER (WHERE result='pass'), count(*) FILTER (WHERE result='fail'),
		       count(*) FILTER (WHERE result='hold'),
		       COALESCE(sum(inspected_quantity),0)::text, COALESCE(sum(passed_quantity),0)::text,
		       COALESCE(sum(failed_quantity),0)::text
		FROM qc_inspections WHERE tenant_id=$1 AND inspection_date BETWEEN $2 AND $3`,
		p.ActiveTenant.ID, rg.From, rg.To).Scan(&inspections, &passed, &failed, &held, &inspectedQty, &passedQty, &failedQty)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT severity, count(*), COALESCE(sum(quantity),0)::text
		FROM defects WHERE tenant_id=$1 AND created_at::date BETWEEN $2 AND $3
		GROUP BY severity ORDER BY severity`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	defects := []map[string]any{}
	for rows.Next() {
		var severity, qty string
		var count int
		if err := rows.Scan(&severity, &count, &qty); err != nil {
			a.fail(w, r, err)
			return
		}
		defects = append(defects, map[string]any{"severity": severity, "count": count, "quantity": qty})
	}
	var reworkOpen, reworkClosed int
	var reworkQty string
	_ = a.pool.QueryRow(r.Context(), `
		SELECT count(*) FILTER (WHERE status NOT IN ('closed','cancelled','accepted')),
		       count(*) FILTER (WHERE status IN ('closed','accepted')),
		       COALESCE(sum(quantity),0)::text
		FROM rework_orders WHERE tenant_id=$1 AND created_at::date BETWEEN $2 AND $3`,
		p.ActiveTenant.ID, rg.From, rg.To).Scan(&reworkOpen, &reworkClosed, &reworkQty)
	writeData(w, http.StatusOK, map[string]any{
		"from": rg.From, "to": rg.To,
		"inspections": map[string]any{"total": inspections, "passed": passed, "failed": failed, "held": held,
			"inspected_quantity": inspectedQty, "passed_quantity": passedQty, "failed_quantity": failedQty},
		"defects": defects,
		"rework":  map[string]any{"open": reworkOpen, "closed": reworkClosed, "quantity": reworkQty},
	}, nil)
}

func (a *API) handleDispatchReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT d.status, count(*), COALESCE(sum(dl.quantity),0)::text
		FROM deliveries d
		LEFT JOIN delivery_lines dl ON dl.tenant_id=d.tenant_id AND dl.delivery_id=d.id
		WHERE d.tenant_id=$1 AND d.delivery_date BETWEEN $2 AND $3
		GROUP BY d.status ORDER BY d.status`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	byStatus := []map[string]any{}
	for rows.Next() {
		var status, qty string
		var count int
		if err := rows.Scan(&status, &count, &qty); err != nil {
			a.fail(w, r, err)
			return
		}
		byStatus = append(byStatus, map[string]any{"status": status, "count": count, "quantity": qty})
	}
	var late int
	_ = a.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM deliveries d
		JOIN sales_orders o ON o.tenant_id=d.tenant_id AND o.id=d.order_id
		WHERE d.tenant_id=$1 AND d.status='delivered' AND d.delivery_date > o.promised_delivery_date
		  AND d.delivery_date BETWEEN $2 AND $3`, p.ActiveTenant.ID, rg.From, rg.To).Scan(&late)
	writeData(w, http.StatusOK, map[string]any{"from": rg.From, "to": rg.To, "by_status": byStatus, "late_deliveries": late}, nil)
}

func (a *API) handleProfitabilityReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var revenue, paid, expenses string
	err = a.pool.QueryRow(r.Context(), `
		SELECT
			(SELECT COALESCE(sum(grand_total),0)::text FROM sales_invoices
			   WHERE tenant_id=$1 AND invoice_date BETWEEN $2 AND $3 AND status <> 'void'),
			(SELECT COALESCE(sum(amount_paid),0)::text FROM sales_invoices
			   WHERE tenant_id=$1 AND invoice_date BETWEEN $2 AND $3 AND status <> 'void'),
			(SELECT COALESCE(sum(amount + tax_amount),0)::text FROM expenses
			   WHERE tenant_id=$1 AND expense_date BETWEEN $2 AND $3 AND status <> 'rejected')
	`, p.ActiveTenant.ID, rg.From, rg.To).Scan(&revenue, &paid, &expenses)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rev := decimal.RequireFromString(revenue)
	exp := decimal.RequireFromString(expenses)
	net := rev.Sub(exp)
	rows, err := a.pool.Query(r.Context(), `
		SELECT to_char(invoice_date,'YYYY-MM'), COALESCE(sum(grand_total),0)::text,
		       COALESCE(sum(amount_paid),0)::text
		FROM sales_invoices
		WHERE tenant_id=$1 AND invoice_date BETWEEN $2 AND $3 AND status <> 'void'
		GROUP BY 1 ORDER BY 1`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	monthly := []map[string]any{}
	for rows.Next() {
		var month, rev, paid string
		if err := rows.Scan(&month, &rev, &paid); err != nil {
			a.fail(w, r, err)
			return
		}
		monthly = append(monthly, map[string]any{"month": month, "revenue": rev, "received": paid})
	}
	costRatio := decimal.Zero
	if rev.GreaterThan(decimal.Zero) {
		costRatio = exp.Div(rev)
	}
	type profitRow struct {
		id, name, revenue, received, cost, margin string
		count                                     int
	}
	buildRows := func(query string) []map[string]any {
		rows, err := a.pool.Query(r.Context(), query, p.ActiveTenant.ID, rg.From, rg.To)
		if err != nil {
			return []map[string]any{}
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, name, revRaw, paidRaw string
			var count int
			if err := rows.Scan(&id, &name, &count, &revRaw, &paidRaw); err != nil {
				continue
			}
			revValue := decimal.RequireFromString(revRaw)
			cost := revValue.Mul(costRatio).Round(2)
			margin := revValue.Sub(cost)
			out = append(out, map[string]any{
				"id": id, "name": name, "count": count,
				"revenue": revValue.StringFixed(2), "received": decimal.RequireFromString(paidRaw).StringFixed(2),
				"estimated_cost": cost.StringFixed(2), "margin": margin.StringFixed(2),
			})
			_ = profitRow{}
		}
		return out
	}
	customers := buildRows(`SELECT c.id::text, c.name, count(i.id), COALESCE(sum(i.grand_total),0)::text,
		COALESCE(sum(i.amount_paid),0)::text
		FROM sales_invoices i JOIN customers c ON c.tenant_id=i.tenant_id AND c.id=i.customer_id
		WHERE i.tenant_id=$1 AND i.invoice_date BETWEEN $2 AND $3 AND i.status <> 'void'
		GROUP BY c.id, c.name ORDER BY sum(i.grand_total) DESC LIMIT 50`)
	orders := buildRows(`SELECT o.id::text, o.order_number || ' · ' || c.name, count(i.id),
		COALESCE(sum(i.grand_total), o.grand_total)::text, COALESCE(sum(i.amount_paid),0)::text
		FROM sales_orders o JOIN customers c ON c.tenant_id=o.tenant_id AND c.id=o.customer_id
		LEFT JOIN sales_invoices i ON i.tenant_id=o.tenant_id AND i.order_id=o.id AND i.status <> 'void'
		WHERE o.tenant_id=$1 AND o.received_date BETWEEN $2 AND $3 AND o.status NOT IN ('cancelled','closed')
		GROUP BY o.id, o.order_number, c.name, o.grand_total
		ORDER BY COALESCE(sum(i.grand_total), o.grand_total) DESC LIMIT 100`)
	products := []map[string]any{}
	prodRows, err := a.pool.Query(r.Context(), `
		SELECT l.description, count(DISTINCT l.invoice_id), COALESCE(sum(l.taxable_amount),0)::text,
		       COALESCE(sum(l.taxable_amount),0)::text
		FROM sales_invoice_lines l JOIN sales_invoices i ON i.tenant_id=l.tenant_id AND i.id=l.invoice_id
		WHERE l.tenant_id=$1 AND i.invoice_date BETWEEN $2 AND $3 AND i.status <> 'void'
		GROUP BY l.description ORDER BY sum(l.taxable_amount) DESC LIMIT 50`, p.ActiveTenant.ID, rg.From, rg.To)
	if err == nil {
		defer prodRows.Close()
		for prodRows.Next() {
			var name, revRaw, paidRaw string
			var count int
			if err := prodRows.Scan(&name, &count, &revRaw, &paidRaw); err != nil {
				continue
			}
			revValue := decimal.RequireFromString(revRaw)
			cost := revValue.Mul(costRatio).Round(2)
			products = append(products, map[string]any{
				"name": name, "count": count, "revenue": revValue.StringFixed(2),
				"estimated_cost": cost.StringFixed(2), "margin": revValue.Sub(cost).StringFixed(2),
			})
		}
	}
	writeData(w, http.StatusOK, map[string]any{
		"from": rg.From, "to": rg.To,
		"revenue": revenue, "received": paid, "expenses": expenses,
		"gross_profit": moneyString(net), "monthly": monthly,
		"cost_ratio_percent": costRatio.Mul(decimal.NewFromInt(100)).StringFixed(2),
		"customers":          customers, "products": products, "orders": orders,
	}, nil)
}

func (a *API) handleLabourReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT w.id, w.worker_code, w.name, w.wage_type, w.rate::text,
		       count(a.id) FILTER (WHERE a.status IN ('present','half_day')),
		       COALESCE(sum(a.hours),0)::text, COALESCE(sum(a.overtime_hours),0)::text,
		       COALESCE((SELECT sum(pe.good_quantity) FROM production_entries pe
		           WHERE pe.tenant_id=w.tenant_id AND pe.worker_id=w.id
		             AND pe.production_date BETWEEN $2 AND $3),0)::text
		FROM workers w
		LEFT JOIN worker_attendance a ON a.tenant_id=w.tenant_id AND a.worker_id=w.id
		    AND a.attendance_date BETWEEN $2 AND $3
		WHERE w.tenant_id=$1 AND w.status='active'
		GROUP BY w.id,w.worker_code,w.name,w.wage_type,w.rate ORDER BY w.name`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name, wageType, rate, hours, overtime, good string
		var days int
		if err := rows.Scan(&id, &code, &name, &wageType, &rate, &days, &hours, &overtime, &good); err != nil {
			a.fail(w, r, err)
			return
		}
		wage := calculateWage(wageType, rate, days, hours, overtime, good)
		out = append(out, map[string]any{"worker_id": id, "worker_code": code, "name": name,
			"wage_type": wageType, "rate": rate, "paid_days": days, "hours": hours,
			"overtime_hours": overtime, "good_quantity": good, "estimated_wage": wage})
	}
	writeData(w, http.StatusOK, out, map[string]any{"from": rg.From, "to": rg.To})
}

func calculateWage(wageType, rate string, days int, hours, overtime, good string) string {
	r := decimal.RequireFromString(rate)
	switch wageType {
	case "daily":
		return moneyString(r.Mul(decimal.NewFromInt(int64(days))))
	case "hourly":
		h := decimal.RequireFromString(hours)
		ot := decimal.RequireFromString(overtime)
		return moneyString(r.Mul(h).Add(r.Mul(ot).Mul(decimal.NewFromFloat(1.5))))
	case "piece_rate":
		return moneyString(r.Mul(decimal.RequireFromString(good)))
	default: // monthly: prorate by paid days over the report period
		daysInRange := 30
		return moneyString(r.Mul(decimal.NewFromInt(int64(days))).Div(decimal.NewFromInt(int64(daysInRange))))
	}
}

func (a *API) handleOrderRegisterReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT o.status, count(*), COALESCE(sum(o.grand_total),0)::text
		FROM sales_orders o
		WHERE o.tenant_id=$1 AND o.received_date BETWEEN $2 AND $3
		GROUP BY o.status ORDER BY o.status`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	byStatus := []map[string]any{}
	var totalCount int
	totalValue := decimal.Zero
	for rows.Next() {
		var status, value string
		var count int
		if err := rows.Scan(&status, &count, &value); err != nil {
			a.fail(w, r, err)
			return
		}
		totalCount += count
		if d, err := decimal.NewFromString(value); err == nil {
			totalValue = totalValue.Add(d)
		}
		byStatus = append(byStatus, map[string]any{"status": status, "count": count, "value": value})
	}
	lateRows, err := a.pool.Query(r.Context(), `
		SELECT o.order_number, c.name, o.promised_delivery_date::text, o.status, o.grand_total::text,
		       GREATEST(CURRENT_DATE - o.promised_delivery_date, 0)
		FROM sales_orders o JOIN customers c ON c.tenant_id=o.tenant_id AND c.id=o.customer_id
		WHERE o.tenant_id=$1 AND o.status NOT IN ('completed','cancelled','closed')
		  AND o.promised_delivery_date < CURRENT_DATE
		ORDER BY o.promised_delivery_date LIMIT 50`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer lateRows.Close()
	overdue := []map[string]any{}
	for lateRows.Next() {
		var number, customer, promised, status, value string
		var days int
		if err := lateRows.Scan(&number, &customer, &promised, &status, &value, &days); err != nil {
			a.fail(w, r, err)
			return
		}
		overdue = append(overdue, map[string]any{"order_number": number, "customer": customer,
			"promised_delivery_date": promised, "status": status, "value": value, "days_late": days})
	}
	writeData(w, http.StatusOK, map[string]any{"from": rg.From, "to": rg.To,
		"total_orders": totalCount, "total_value": moneyString(totalValue),
		"by_status": byStatus, "overdue": overdue}, nil)
}

func (a *API) handleStockLedgerReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT t.transaction_type, count(DISTINCT t.id),
		       COALESCE(sum(l.quantity),0)::text, COALESCE(sum(l.value),0)::text
		FROM inventory_transactions t
		JOIN inventory_transaction_lines l ON l.tenant_id=t.tenant_id AND l.transaction_id=t.id
		WHERE t.tenant_id=$1 AND t.status='posted' AND t.transaction_date BETWEEN $2 AND $3
		GROUP BY t.transaction_type ORDER BY t.transaction_type`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	byType := []map[string]any{}
	var totalValue decimal.Decimal
	for rows.Next() {
		var transactionType, qty, value string
		var count int
		if err := rows.Scan(&transactionType, &count, &qty, &value); err != nil {
			a.fail(w, r, err)
			return
		}
		if d, err := decimal.NewFromString(value); err == nil {
			totalValue = totalValue.Add(d)
		}
		byType = append(byType, map[string]any{"transaction_type": transactionType, "count": count,
			"quantity": qty, "value": value})
	}
	writeData(w, http.StatusOK, map[string]any{"from": rg.From, "to": rg.To,
		"total_value": moneyString(totalValue), "by_type": byType}, nil)
}

func (a *API) handleShortageReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT m.id, m.code, m.name, m.reorder_level::text, m.reorder_quantity::text,
		       COALESCE(SUM(b.on_hand_quantity - b.reserved_quantity),0)::text
		FROM materials m
		LEFT JOIN inventory_balances b ON b.tenant_id=m.tenant_id AND b.material_id=m.id
		WHERE m.tenant_id=$1 AND m.status='active' AND m.reorder_level > 0
		GROUP BY m.id, m.code, m.name, m.reorder_level, m.reorder_quantity
		HAVING COALESCE(SUM(b.on_hand_quantity - b.reserved_quantity),0) < m.reorder_level
		ORDER BY (m.reorder_level - COALESCE(SUM(b.on_hand_quantity - b.reserved_quantity),0)) DESC`,
		p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name, reorderLevel, reorderQuantity, available string
		if err := rows.Scan(&id, &code, &name, &reorderLevel, &reorderQuantity, &available); err != nil {
			a.fail(w, r, err)
			return
		}
		level, _ := decimal.NewFromString(reorderLevel)
		have, _ := decimal.NewFromString(available)
		out = append(out, map[string]any{"material_id": id, "code": code, "name": name,
			"reorder_level": reorderLevel, "reorder_quantity": reorderQuantity,
			"available": available, "shortage": level.Sub(have).StringFixed(6)})
	}
	writeData(w, http.StatusOK, out, map[string]any{"rows": len(out)})
}

func (a *API) handleMachineUtilisationReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT m.id, m.machine_code, m.name, m.status,
		       COALESCE(sum(e.hours_worked),0)::text, COALESCE(sum(e.good_quantity),0)::text,
		       count(e.id)
		FROM machines m
		LEFT JOIN production_entries e ON e.tenant_id=m.tenant_id AND e.machine_id=m.id
		     AND e.status='posted' AND e.production_date BETWEEN $2 AND $3
		WHERE m.tenant_id=$1
		GROUP BY m.id, m.machine_code, m.name, m.status ORDER BY m.machine_code`,
		p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name, status, hours, output string
		var entries int
		if err := rows.Scan(&id, &code, &name, &status, &hours, &output, &entries); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"machine_id": id, "machine_code": code, "name": name,
			"status": status, "hours_worked": hours, "good_quantity": output, "entries": entries})
	}
	writeData(w, http.StatusOK, out, map[string]any{"from": rg.From, "to": rg.To})
}

func (a *API) handleExpenseReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT category, count(*), COALESCE(sum(amount),0)::text, COALESCE(sum(tax_amount),0)::text
		FROM expenses
		WHERE tenant_id=$1 AND expense_date BETWEEN $2 AND $3 AND status <> 'rejected'
		GROUP BY category ORDER BY COALESCE(sum(amount),0) DESC`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	byCategory := []map[string]any{}
	var total decimal.Decimal
	for rows.Next() {
		var category, amount, tax string
		var count int
		if err := rows.Scan(&category, &count, &amount, &tax); err != nil {
			a.fail(w, r, err)
			return
		}
		if d, err := decimal.NewFromString(amount); err == nil {
			total = total.Add(d)
		}
		byCategory = append(byCategory, map[string]any{"category": category, "count": count,
			"amount": amount, "tax": tax})
	}
	methodRows, err := a.pool.Query(r.Context(), `
		SELECT payment_method, COALESCE(sum(amount),0)::text FROM expenses
		WHERE tenant_id=$1 AND expense_date BETWEEN $2 AND $3 AND status <> 'rejected'
		GROUP BY payment_method ORDER BY payment_method`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer methodRows.Close()
	byMethod := []map[string]any{}
	for methodRows.Next() {
		var method, amount string
		if err := methodRows.Scan(&method, &amount); err != nil {
			a.fail(w, r, err)
			return
		}
		byMethod = append(byMethod, map[string]any{"payment_method": method, "amount": amount})
	}
	writeData(w, http.StatusOK, map[string]any{"from": rg.From, "to": rg.To,
		"total": moneyString(total), "by_category": byCategory, "by_payment_method": byMethod}, nil)
}

func (a *API) handleTaxSummaryReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var outputTax, inputTax, taxableSales, taxablePurchases string
	err = a.pool.QueryRow(r.Context(), `
		SELECT COALESCE(sum(tax_total),0)::text, COALESCE(sum(subtotal),0)::text
		FROM sales_invoices
		WHERE tenant_id=$1 AND invoice_date BETWEEN $2 AND $3 AND status NOT IN ('draft','void')`,
		p.ActiveTenant.ID, rg.From, rg.To).Scan(&outputTax, &taxableSales)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	err = a.pool.QueryRow(r.Context(), `
		SELECT COALESCE(sum(tax_total),0)::text, COALESCE(sum(subtotal),0)::text
		FROM supplier_bills
		WHERE tenant_id=$1 AND bill_date BETWEEN $2 AND $3 AND status <> 'void'`,
		p.ActiveTenant.ID, rg.From, rg.To).Scan(&inputTax, &taxablePurchases)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	output, _ := decimal.NewFromString(outputTax)
	input, _ := decimal.NewFromString(inputTax)
	net := output.Sub(input)
	regime := strings.ToLower(strings.TrimSpace(a.tenantPreferenceString(r, p.ActiveTenant.ID, "tax.regime")))
	if regime == "" || !validTaxRegime(regime) {
		regime = "india_gst"
	}
	writeData(w, http.StatusOK, map[string]any{"from": rg.From, "to": rg.To,
		"output_tax": outputTax, "input_tax": inputTax, "net_tax": moneyString(net),
		"taxable_sales": taxableSales, "taxable_purchases": taxablePurchases,
		"regime": regime, "tax_label": taxRegimeLabel(regime),
		"currency": p.ActiveTenant.Currency}, nil)
}
