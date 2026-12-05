package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListOutsourcedOperations(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "production.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT o.id, o.work_order_id, wo.work_order_number, o.supplier_id, s.name, o.operation,
		       o.sent_quantity::text, o.accepted_quantity::text, o.rejected_quantity::text,
		       o.charges::text, o.status, o.sent_date::text, COALESCE(o.expected_return_date::text,'')
		FROM outsourced_operations o
		JOIN work_orders wo ON wo.tenant_id=o.tenant_id AND wo.id=o.work_order_id
		JOIN suppliers s ON s.tenant_id=o.tenant_id AND s.id=o.supplier_id
		WHERE o.tenant_id=$1 ORDER BY o.created_at DESC LIMIT 200`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, workOrderID, orderNumber, supplierID, supplierName, operation string
		var sent, accepted, rejected, charges, status, sentDate, expected string
		if err := rows.Scan(&id, &workOrderID, &orderNumber, &supplierID, &supplierName, &operation,
			&sent, &accepted, &rejected, &charges, &status, &sentDate, &expected); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "work_order_id": workOrderID,
			"work_order_number": orderNumber, "supplier_id": supplierID, "supplier_name": supplierName,
			"operation": operation, "sent_quantity": sent, "accepted_quantity": accepted,
			"rejected_quantity": rejected, "charges": charges, "status": status,
			"sent_date": sentDate, "expected_return_date": expected})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleListSubcontractBills(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT b.id, b.outsourced_operation_id, wo.work_order_number, b.supplier_id, s.name,
		       b.bill_number, b.bill_date::text, b.invoice_quantity::text, b.invoice_amount::text,
		       b.accepted_quantity::text, b.expected_amount::text, b.quantity_variance::text,
		       b.amount_variance::text, b.status, COALESCE(b.notes,''), b.created_at
		FROM subcontract_bills b
		JOIN outsourced_operations o ON o.tenant_id=b.tenant_id AND o.id=b.outsourced_operation_id
		JOIN work_orders wo ON wo.tenant_id=o.tenant_id AND wo.id=o.work_order_id
		JOIN suppliers s ON s.tenant_id=b.tenant_id AND s.id=b.supplier_id
		WHERE b.tenant_id=$1 ORDER BY b.bill_date DESC, b.created_at DESC LIMIT 200`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, operationID, orderNumber, supplierID, supplierName, billNumber, billDate string
		var invoiceQty, invoiceAmount, accepted, expected, qtyVariance, amountVariance, status, notes string
		var createdAt time.Time
		if err := rows.Scan(&id, &operationID, &orderNumber, &supplierID, &supplierName, &billNumber,
			&billDate, &invoiceQty, &invoiceAmount, &accepted, &expected, &qtyVariance,
			&amountVariance, &status, &notes, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "outsourced_operation_id": operationID,
			"work_order_number": orderNumber, "supplier_id": supplierID, "supplier_name": supplierName,
			"bill_number": billNumber, "bill_date": billDate, "invoice_quantity": invoiceQty,
			"invoice_amount": invoiceAmount, "accepted_quantity": accepted,
			"expected_amount": expected, "quantity_variance": qtyVariance,
			"amount_variance": amountVariance, "status": status, "notes": notes,
			"created_at": createdAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateSubcontractBill(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.edit") {
		return
	}
	var req struct {
		OperationID     string `json:"outsourced_operation_id"`
		BillNumber      string `json:"bill_number"`
		BillDate        string `json:"bill_date"`
		InvoiceQuantity string `json:"invoice_quantity"`
		InvoiceAmount   string `json:"invoice_amount"`
		Notes           string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.OperationID); err != nil {
		a.fail(w, r, invalid("outsourced_operation_id", "INVALID", "Select a valid outsourced operation."))
		return
	}
	req.BillNumber = strings.TrimSpace(req.BillNumber)
	if req.BillNumber == "" || len(req.BillNumber) > 80 {
		a.fail(w, r, invalid("bill_number", "REQUIRED", "Bill number is required."))
		return
	}
	date, err := parseDate(req.BillDate, "bill_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	qty, err := parseDecimal(defaultZeroString(req.InvoiceQuantity), "invoice_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	amount, err := parseDecimal(defaultZeroString(req.InvoiceAmount), "invoice_amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var supplierID string
	if err := a.pool.QueryRow(r.Context(), `SELECT supplier_id::text FROM outsourced_operations WHERE tenant_id=$1 AND id=$2`,
		tenantID, req.OperationID).Scan(&supplierID); err != nil {
		a.fail(w, r, invalid("outsourced_operation_id", "NOT_FOUND", "Outsourced operation was not found."))
		return
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO subcontract_bills (tenant_id, outsourced_operation_id, supplier_id, bill_number,
		  bill_date, invoice_quantity, invoice_amount, notes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9) RETURNING id`,
		tenantID, req.OperationID, supplierID, req.BillNumber, date.Format("2006-01-02"),
		qty.String(), amount.StringFixed(4), nullIfEmpty(req.Notes), p.User.ID).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "procurement.subcontract_bill_created", EntityType: "subcontract_bill", EntityID: &id,
		After:         map[string]any{"bill_number": req.BillNumber, "amount": amount.StringFixed(2)},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleReconcileSubcontractBill(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var invoiceQty, invoiceAmount, expected, qtyVariance, amountVariance, status, accepted string
	err := a.pool.QueryRow(r.Context(), `
		SELECT b.invoice_quantity::text, b.invoice_amount::text,
		       (o.charges * CASE WHEN o.sent_quantity > 0 THEN o.accepted_quantity / o.sent_quantity ELSE 0 END)::text,
		       (b.invoice_quantity - o.accepted_quantity)::text,
		       (b.invoice_amount - (o.charges * CASE WHEN o.sent_quantity > 0 THEN o.accepted_quantity / o.sent_quantity ELSE 0 END))::text,
		       b.status, o.accepted_quantity::text
		FROM subcontract_bills b
		JOIN outsourced_operations o ON o.tenant_id=b.tenant_id AND o.id=b.outsourced_operation_id
		WHERE b.tenant_id=$1 AND b.id=$2`, tenantID, id).
		Scan(&invoiceQty, &invoiceAmount, &expected, &qtyVariance, &amountVariance, &status, &accepted)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if status == "approved" {
		a.fail(w, r, invalid("status", "INVALID_STATE", "Approved bills cannot be reconciled again."))
		return
	}
	matched := decimal.RequireFromString(qtyVariance).Abs().LessThanOrEqual(decimal.NewFromFloat(0.0001)) &&
		decimal.RequireFromString(amountVariance).Abs().LessThanOrEqual(decimal.NewFromFloat(0.01))
	newStatus := "disputed"
	if matched {
		newStatus = "matched"
	}
	if _, err := a.pool.Exec(r.Context(), `
		UPDATE subcontract_bills SET accepted_quantity=$3, expected_amount=$4, quantity_variance=$5,
		    amount_variance=$6, status=$7, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenantID, id, accepted, expected, qtyVariance, amountVariance, newStatus); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "procurement.subcontract_bill_reconciled", EntityType: "subcontract_bill", EntityID: &id,
		After: map[string]any{"status": newStatus, "amount_variance": amountVariance,
			"quantity_variance": qtyVariance},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusOK, map[string]any{"status": newStatus,
		"expected_amount":   decimal.RequireFromString(expected).StringFixed(2),
		"amount_variance":   decimal.RequireFromString(amountVariance).StringFixed(2),
		"quantity_variance": decimal.RequireFromString(qtyVariance).StringFixed(6),
		"accepted_quantity": decimal.RequireFromString(accepted).StringFixed(6)}, nil)
}

func (a *API) handleSubcontractQualityReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT s.id, s.code, s.name,
		       COALESCE(sum(o.sent_quantity),0)::text, COALESCE(sum(o.accepted_quantity),0)::text,
		       COALESCE(sum(o.rejected_quantity),0)::text, COALESCE(sum(o.charges),0)::text,
		       count(DISTINCT o.id),
		       COALESCE(avg(EXTRACT(EPOCH FROM (o.updated_at - o.sent_date::timestamptz))/86400),0)::text,
		       COALESCE(sum(b.amount_variance),0)::text,
		       count(b.id) FILTER (WHERE b.status='disputed')
		FROM outsourced_operations o
		JOIN suppliers s ON s.tenant_id=o.tenant_id AND s.id=o.supplier_id
		LEFT JOIN subcontract_bills b ON b.tenant_id=o.tenant_id AND b.outsourced_operation_id=o.id
		WHERE o.tenant_id=$1 AND o.sent_date BETWEEN $2 AND $3
		GROUP BY s.id, s.code, s.name ORDER BY sum(o.sent_quantity) DESC`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name, sent, accepted, rejected, charges, turn, variance string
		var jobs, disputed int
		if err := rows.Scan(&id, &code, &name, &sent, &accepted, &rejected, &charges, &jobs,
			&turn, &variance, &disputed); err != nil {
			a.fail(w, r, err)
			return
		}
		rejection := decimal.Zero
		sentValue := decimal.RequireFromString(sent)
		if sentValue.GreaterThan(decimal.Zero) {
			rejection = decimal.RequireFromString(rejected).Div(sentValue).Mul(decimal.NewFromInt(100))
		}
		out = append(out, map[string]any{"supplier_id": id, "code": code, "name": name,
			"jobs": jobs, "sent_quantity": sent, "accepted_quantity": accepted,
			"rejected_quantity": rejected, "rejection_percent": rejection.StringFixed(2),
			"charges": charges, "average_turnaround_days": decimal.RequireFromString(turn).StringFixed(1),
			"bill_variance": decimal.RequireFromString(variance).StringFixed(2), "disputed_bills": disputed})
	}
	writeData(w, http.StatusOK, map[string]any{"from": rg.From, "to": rg.To, "suppliers": out}, nil)
}
