package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleSalesReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	if from == "" {
		from = time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	}
	if to == "" {
		to = time.Now().Format("2006-01-02")
	}
	var orders, invoices, receipts, expenses int
	var orderValue, invoiceValue, receiptValue, expenseValue string
	err := a.pool.QueryRow(r.Context(), `
		SELECT
			(SELECT count(*) FROM sales_orders WHERE tenant_id=$1 AND received_date BETWEEN $2 AND $3),
			(SELECT COALESCE(sum(grand_total),0)::text FROM sales_orders WHERE tenant_id=$1 AND received_date BETWEEN $2 AND $3),
			(SELECT count(*) FROM sales_invoices WHERE tenant_id=$1 AND invoice_date BETWEEN $2 AND $3 AND status <> 'void'),
			(SELECT COALESCE(sum(grand_total),0)::text FROM sales_invoices WHERE tenant_id=$1 AND invoice_date BETWEEN $2 AND $3 AND status <> 'void'),
			(SELECT count(*) FROM customer_receipts WHERE tenant_id=$1 AND receipt_date BETWEEN $2 AND $3 AND status='posted'),
			(SELECT COALESCE(sum(amount),0)::text FROM customer_receipts WHERE tenant_id=$1 AND receipt_date BETWEEN $2 AND $3 AND status='posted'),
			(SELECT count(*) FROM expenses WHERE tenant_id=$1 AND expense_date BETWEEN $2 AND $3),
			(SELECT COALESCE(sum(amount + tax_amount),0)::text FROM expenses WHERE tenant_id=$1 AND expense_date BETWEEN $2 AND $3)
	`, p.ActiveTenant.ID, from, to).Scan(&orders, &orderValue, &invoices, &invoiceValue, &receipts, &receiptValue, &expenses, &expenseValue)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"from": from, "to": to,
		"orders":   map[string]any{"count": orders, "value": orderValue},
		"invoices": map[string]any{"count": invoices, "value": invoiceValue},
		"receipts": map[string]any{"count": receipts, "value": receiptValue},
		"expenses": map[string]any{"count": expenses, "value": expenseValue},
	}, nil)
}

func (a *API) handleStockValuationReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT m.id, m.code, m.name, COALESCE(u.code,''),
		       COALESCE(sum(b.on_hand_quantity),0)::text,
		       COALESCE(sum(b.reserved_quantity),0)::text,
		       m.standard_cost::text,
		       COALESCE(sum(b.on_hand_quantity) * m.standard_cost,0)::text
		FROM materials m
		LEFT JOIN inventory_balances b ON b.tenant_id=m.tenant_id AND b.material_id=m.id
		LEFT JOIN units_of_measure u ON u.tenant_id=m.tenant_id AND u.id=m.base_unit_id
		WHERE m.tenant_id=$1
		GROUP BY m.id, m.code, m.name, u.code, m.standard_cost
		ORDER BY m.name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	total := decimal.Zero
	for rows.Next() {
		var id, code, name, unit, onHand, reserved, cost, value string
		if err := rows.Scan(&id, &code, &name, &unit, &onHand, &reserved, &cost, &value); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"material_id": id, "code": code, "name": name, "unit": unit,
			"on_hand": onHand, "reserved": reserved, "standard_cost": cost, "value": value})
		if v, err := decimal.NewFromString(value); err == nil {
			total = total.Add(v)
		}
	}
	writeData(w, http.StatusOK, map[string]any{"materials": out, "total_value": moneyString(total)}, nil)
}

func (a *API) handleAuditLogs(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "audit.view") {
		return
	}
	entityType := strings.TrimSpace(r.URL.Query().Get("entity_type"))
	action := strings.TrimSpace(r.URL.Query().Get("action"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, actor_user_id, action, entity_type, entity_id, reason, correlation_id, created_at
		FROM audit_logs
		WHERE tenant_id=$1 AND ($2='' OR entity_type=$2) AND ($3='' OR action ILIKE $3 ESCAPE '\')
		ORDER BY created_at DESC LIMIT 300`, p.ActiveTenant.ID, entityType, likePattern(action))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, actionValue, entity string
		var actor, entityID, reason, correlation *string
		var created time.Time
		if err := rows.Scan(&id, &actor, &actionValue, &entity, &entityID, &reason, &correlation, &created); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "actor_user_id": actor, "action": actionValue,
			"entity_type": entity, "entity_id": entityID, "reason": reason,
			"correlation_id": correlation, "created_at": created})
	}
	writeData(w, http.StatusOK, out, nil)
}
