package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

type orderChangeLine struct {
	ProductID       string `json:"product_id"`
	VariantID       string `json:"variant_id"`
	VariantCode     string `json:"variant_code"`
	Size            string `json:"size"`
	Color           string `json:"color"`
	Description     string `json:"description"`
	Quantity        string `json:"quantity"`
	Unit            string `json:"unit"`
	UnitRate        string `json:"unit_rate"`
	TaxRate         string `json:"tax_rate"`
	DiscountPercent string `json:"discount_percent"`
}

type orderChangeRequest struct {
	CustomerID           string            `json:"customer_id"`
	PromisedDeliveryDate string            `json:"promised_delivery_date"`
	Notes                string            `json:"notes"`
	Specification        json.RawMessage   `json:"specification"`
	Lines                []orderChangeLine `json:"lines"`
	Reason               string            `json:"reason"`
}

func (a *API) handleReviseOrder(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req orderChangeRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" {
		a.fail(w, r, invalid("reason", "REQUIRED", "A change reason is required after confirmation."))
		return
	}
	tenantID := p.ActiveTenant.ID
	before, err := a.loadOrder(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if before.Status == "cancelled" || before.Status == "closed" || before.Status == "delivered" {
		a.fail(w, r, invalid("status", "INVALID_STATE", "A completed or cancelled order cannot be revised."))
		return
	}
	customerID := before.CustomerID
	if req.CustomerID != "" {
		if _, err := uuid.Parse(req.CustomerID); err != nil {
			a.fail(w, r, invalid("customer_id", "INVALID", "Select a valid customer."))
			return
		}
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM customers WHERE tenant_id=$1 AND id=$2 AND status='active')`,
			tenantID, req.CustomerID).Scan(&exists); err != nil || !exists {
			a.fail(w, r, invalid("customer_id", "NOT_FOUND", "Customer was not found."))
			return
		}
		customerID = req.CustomerID
	}
	promised, err := parseDate(before.PromisedDeliveryDate, "promised_delivery_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if req.PromisedDeliveryDate != "" {
		promised, err = parseDate(req.PromisedDeliveryDate, "promised_delivery_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	received, err := parseDate(before.ReceivedDate, "received_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if promised.Before(received) {
		a.fail(w, r, invalid("promised_delivery_date", "DATE_ORDER", "Delivery date must not precede the order received date."))
		return
	}
	if len(req.Lines) == 0 {
		req.Lines = make([]orderChangeLine, len(before.Lines))
		for i, line := range before.Lines {
			req.Lines[i] = orderChangeLine{ProductID: optionalString(line.ProductID), VariantID: optionalString(line.VariantID),
				VariantCode: optionalString(line.VariantCode), Size: optionalString(line.Size), Color: optionalString(line.Color),
				Description: line.Description, Quantity: line.Quantity,
				Unit: line.Unit, UnitRate: line.UnitRate, TaxRate: line.TaxRate,
				DiscountPercent: line.DiscountPercent}
		}
	}
	if len(req.Lines) > 100 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "An order can have at most 100 lines."))
		return
	}
	type computed struct {
		line        orderChangeLine
		qty         decimal.Decimal
		rate        decimal.Decimal
		tax         decimal.Decimal
		discountPct decimal.Decimal
		gross       decimal.Decimal
		discount    decimal.Decimal
		net         decimal.Decimal
		taxAmt      decimal.Decimal
		total       decimal.Decimal
	}
	var lines []computed
	var pricingLines []pricingLine
	for _, in := range req.Lines {
		snapshot, err := resolveVariantFields(r.Context(), a.pool, tenantID, in.ProductID, in.VariantID, in.Size, in.Color)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		in.ProductID, in.VariantID, in.VariantCode = snapshot.ProductID, snapshot.VariantID, snapshot.VariantCode
		in.Size, in.Color = snapshot.Size, snapshot.Color
		description := strings.TrimSpace(in.Description)
		if description == "" {
			description = snapshot.Description
		}
		if description == "" {
			a.fail(w, r, invalid("description", "REQUIRED", "Each line needs a description or a selected product/variant."))
			return
		}
		in.Description = description
		qty, err := parseDecimal(in.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		rate, err := parseDecimal(in.UnitRate, "unit_rate", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		taxRate := decimal.Zero
		if strings.TrimSpace(in.TaxRate) != "" {
			taxRate, err = parseDecimal(in.TaxRate, "tax_rate", decimal.Zero, decimal.NewFromInt(100), true)
			if err != nil {
				a.fail(w, r, err)
				return
			}
		}
		discountPct := decimal.Zero
		if strings.TrimSpace(in.DiscountPercent) != "" {
			discountPct, err = parseDecimal(in.DiscountPercent, "discount_percent", decimal.Zero, decimal.NewFromInt(100), true)
			if err != nil {
				a.fail(w, r, err)
				return
			}
		}
		gross := qty.Mul(rate)
		discount := gross.Mul(discountPct).Div(decimal.NewFromInt(100))
		net := gross.Sub(discount)
		taxAmt := net.Mul(taxRate).Div(decimal.NewFromInt(100))
		unit := strings.TrimSpace(in.Unit)
		if unit == "" {
			unit = "pcs"
		}
		in.Unit = unit
		pricingLines = append(pricingLines, pricingLine{Gross: gross, Discount: discount, Taxable: net, Tax: taxAmt})
		lines = append(lines, computed{line: in, qty: qty, rate: rate, tax: taxRate,
			discountPct: discountPct, gross: gross, discount: discount, net: net,
			taxAmt: taxAmt, total: net.Add(taxAmt)})
	}
	orderDiscountPct := decimal.RequireFromString(before.OrderDiscountPercent)
	freight := decimal.RequireFromString(before.FreightTotal)
	roundingMode := before.RoundingMode
	schemeCode := ""
	if before.SchemeCode != nil {
		schemeCode = *before.SchemeCode
	}
	scheme, err := a.resolveDiscountScheme(r, tenantID, schemeCode)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	totals, err := computePricing(pricingLines, orderDiscountPct, scheme, freight, roundingMode)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	subtotal := totals.Subtotal
	taxTotal := totals.TaxTotal
	grandTotal := totals.GrandTotal

	impact := map[string]int{"reservations": 0, "work_orders": 0, "deliveries": 0, "invoices": 0}
	var revision int
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		revision = before.Revision + 1
		var reservations, workOrders, deliveries, invoices int
		if err := tx.QueryRow(r.Context(), `
			SELECT
			  (SELECT count(*) FROM stock_reservations WHERE tenant_id=$1 AND source_type='sales_order' AND source_id=$2 AND status='active'),
			  (SELECT count(*) FROM work_orders WHERE tenant_id=$1 AND sales_order_id=$2 AND status NOT IN ('completed','closed','cancelled')),
			  (SELECT count(*) FROM deliveries WHERE tenant_id=$1 AND order_id=$2 AND status <> 'cancelled'),
			  (SELECT count(*) FROM sales_invoices WHERE tenant_id=$1 AND order_id=$2 AND status <> 'void')`,
			tenantID, id).Scan(&reservations, &workOrders, &deliveries, &invoices); err != nil {
			return err
		}
		impact["reservations"] = reservations
		impact["work_orders"] = workOrders
		impact["deliveries"] = deliveries
		impact["invoices"] = invoices
		specification := req.Specification
		if len(specification) > 0 {
			if _, err := tx.Exec(r.Context(), `
				UPDATE sales_orders SET specification=$3, specification_snapshot=$3
				WHERE tenant_id=$1 AND id=$2`, tenantID, id, string(specification)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE sales_orders SET customer_id=$3, promised_delivery_date=$4,
			       notes=CASE WHEN $5='' THEN notes ELSE $5 END,
			       subtotal=$6, tax_total=$7, grand_total=$8, discount_total=$10,
			       scheme_discount=$11, round_off=$12,
			       revision=revision+1, version=version+1, updated_by=$9
			WHERE tenant_id=$1 AND id=$2`,
			tenantID, id, customerID, promised, strings.TrimSpace(req.Notes),
			subtotal.StringFixed(4), taxTotal.StringFixed(4), grandTotal.StringFixed(4), p.User.ID,
			totals.DiscountTotal.StringFixed(4), totals.SchemeDiscount.StringFixed(4),
			totals.RoundOff.StringFixed(4)); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM sales_order_lines WHERE tenant_id=$1 AND order_id=$2`, tenantID, id); err != nil {
			return err
		}
		for i, line := range lines {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO sales_order_lines
					(tenant_id, order_id, product_id, variant_id, variant_code, size, color,
					 description, quantity, unit, unit_rate, tax_rate,
					 discount_percent, discount_amount, line_subtotal, tax_amount, line_total, sort_order)
				VALUES ($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,NULLIF($5,''),NULLIF($6,''),NULLIF($7,''),
				        $8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
				tenantID, id, line.line.ProductID, line.line.VariantID, line.line.VariantCode,
				line.line.Size, line.line.Color, line.line.Description, line.qty.String(), line.line.Unit,
				line.rate.StringFixed(4), line.tax.String(), line.discountPct.StringFixed(4),
				line.discount.StringFixed(4), line.gross.StringFixed(4),
				line.taxAmt.StringFixed(4), line.total.StringFixed(4), i); err != nil {
				return err
			}
		}
		beforeJSON, _ := json.Marshal(before)
		afterJSON, _ := json.Marshal(map[string]any{"customer_id": customerID,
			"promised_delivery_date": promised.Format("2006-01-02"), "subtotal": subtotal.StringFixed(4),
			"tax_total": taxTotal.StringFixed(4), "grand_total": grandTotal.StringFixed(4),
			"lines": req.Lines, "specification": json.RawMessage(specification)})
		impactJSON, _ := json.Marshal(impact)
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO sales_order_revisions
				(tenant_id, order_id, revision_number, reason, changed_by, before_json, after_json, impact_json)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			tenantID, id, revision, req.Reason, p.User.ID, beforeJSON, afterJSON, impactJSON); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'order.revised','sales_order',$2,$3)`,
			tenantID, id, map[string]any{"revision": revision, "reason": req.Reason, "impact": impact}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "order.revised", EntityType: "sales_order", EntityID: &id,
			Before: map[string]any{"grand_total": before.GrandTotal, "revision": before.Revision},
			After:  map[string]any{"grand_total": grandTotal.StringFixed(4), "revision": revision, "impact": impact},
			Reason: req.Reason, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	order, err := a.loadOrder(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, order, map[string]any{"revision": revision, "impact": impact})
}

type orderTimelineEvent struct {
	OccurredAt string `json:"occurred_at"`
	EventType  string `json:"event_type"`
	Summary    string `json:"summary"`
	Actor      string `json:"actor,omitempty"`
	Reference  string `json:"reference,omitempty"`
}

func (a *API) handleOrderTimeline(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM sales_orders WHERE tenant_id=$1 AND id=$2)`,
		tenantID, id).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}
	events := []orderTimelineEvent{}
	appendRows := func(query string, args ...any) error {
		rows, err := a.pool.Query(r.Context(), query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e orderTimelineEvent
			var when time.Time
			var actor *string
			if err := rows.Scan(&when, &e.EventType, &e.Summary, &actor, &e.Reference); err != nil {
				return err
			}
			e.OccurredAt = when.Format(time.RFC3339)
			if actor != nil {
				e.Actor = *actor
			}
			events = append(events, e)
		}
		return rows.Err()
	}
	if err := appendRows(`
		SELECT a.created_at, a.action, COALESCE(NULLIF(a.reason,''), a.action),
		       u.display_name, COALESCE(a.entity_type,'')
		FROM audit_logs a LEFT JOIN users u ON u.id=a.actor_user_id
		WHERE a.tenant_id=$1 AND a.entity_type='sales_order' AND a.entity_id=$2
		ORDER BY a.created_at DESC`, tenantID, id); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := appendRows(`
		SELECT pe.created_at, 'production_entry',
		       pe.entry_number || ' · ' || pe.good_quantity::text || ' good',
		       u.display_name, wo.work_order_number
		FROM production_entries pe
		JOIN work_orders wo ON wo.tenant_id=pe.tenant_id AND wo.id=pe.work_order_id
		LEFT JOIN users u ON u.id=pe.entered_by
		WHERE pe.tenant_id=$1 AND wo.sales_order_id=$2
		ORDER BY pe.created_at DESC`, tenantID, id); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := appendRows(`
		SELECT d.created_at, 'delivery', d.delivery_number || ' · ' || d.status,
		       u.display_name, d.delivery_number
		FROM deliveries d LEFT JOIN users u ON u.id=d.created_by
		WHERE d.tenant_id=$1 AND d.order_id=$2
		ORDER BY d.created_at DESC`, tenantID, id); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := appendRows(`
		SELECT i.created_at, 'invoice', i.invoice_number || ' · ' || i.status,
		       u.display_name, i.invoice_number
		FROM sales_invoices i LEFT JOIN users u ON u.id=i.created_by
		WHERE i.tenant_id=$1 AND i.order_id=$2
		ORDER BY i.created_at DESC`, tenantID, id); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := appendRows(`
		SELECT r.created_at, 'payment', r.receipt_number || ' · ' || ra.amount::text,
		       u.display_name, r.receipt_number
		FROM receipt_allocations ra
		JOIN customer_receipts r ON r.tenant_id=ra.tenant_id AND r.id=ra.receipt_id
		JOIN sales_invoices i ON i.tenant_id=ra.tenant_id AND i.id=ra.invoice_id
		LEFT JOIN users u ON u.id=r.created_by
		WHERE ra.tenant_id=$1 AND i.order_id=$2
		ORDER BY r.created_at DESC`, tenantID, id); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, events, nil)
}

func (a *API) handleOrderRevisions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT r.revision_number, r.reason, r.changed_at, u.display_name, r.before_json, r.after_json, r.impact_json
		FROM sales_order_revisions r LEFT JOIN users u ON u.id=r.changed_by
		WHERE r.tenant_id=$1 AND r.order_id=$2 ORDER BY r.revision_number DESC`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var number int
		var reason string
		var changedAt time.Time
		var actor *string
		var beforeJSON, afterJSON, impactJSON []byte
		if err := rows.Scan(&number, &reason, &changedAt, &actor, &beforeJSON, &afterJSON, &impactJSON); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"revision": number, "reason": reason, "changed_at": changedAt,
			"actor": actor, "before": json.RawMessage(beforeJSON), "after": json.RawMessage(afterJSON),
			"impact": json.RawMessage(impactJSON)})
	}
	writeData(w, http.StatusOK, out, nil)
}
