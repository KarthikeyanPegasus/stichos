package httpapi

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/metering"
	"github.com/sewio/sewio/internal/numbering"
)

type orderLine struct {
	ID                string  `json:"id"`
	ProductID         *string `json:"product_id,omitempty"`
	VariantID         *string `json:"variant_id,omitempty"`
	VariantCode       *string `json:"variant_code,omitempty"`
	Size              *string `json:"size,omitempty"`
	Color             *string `json:"color,omitempty"`
	Description       string  `json:"description"`
	Quantity          string  `json:"quantity"`
	Unit              string  `json:"unit"`
	UnitRate          string  `json:"unit_rate"`
	TaxRate           string  `json:"tax_rate"`
	DiscountPercent   string  `json:"discount_percent"`
	DiscountAmount    string  `json:"discount_amount"`
	LineSubtotal      string  `json:"line_subtotal"`
	TaxAmount         string  `json:"tax_amount"`
	LineTotal         string  `json:"line_total"`
	DeliveredQuantity string  `json:"delivered_quantity"`
}

type salesOrder struct {
	ID                    string          `json:"id"`
	OrderNumber           string          `json:"order_number"`
	CustomerID            string          `json:"customer_id"`
	CustomerName          string          `json:"customer_name"`
	ReceivedDate          string          `json:"received_date"`
	PromisedDeliveryDate  string          `json:"promised_delivery_date"`
	Status                string          `json:"status"`
	Priority              string          `json:"priority"`
	Currency              string          `json:"currency"`
	Subtotal              string          `json:"subtotal"`
	TaxTotal              string          `json:"tax_total"`
	GrandTotal            string          `json:"grand_total"`
	GSM                   *string         `json:"gsm,omitempty"`
	LoopLength            *string         `json:"loop_length,omitempty"`
	Texture               *string         `json:"texture,omitempty"`
	MillName              *string         `json:"mill_name,omitempty"`
	YarnThicknessCounts   *string         `json:"yarn_thickness_counts,omitempty"`
	YarnBagCount          *int            `json:"yarn_bag_count,omitempty"`
	ErrorRate             *string         `json:"error_rate,omitempty"`
	RollWeight            *string         `json:"roll_weight,omitempty"`
	SalesRepID            *string         `json:"sales_rep_user_id,omitempty"`
	SalesRepName          *string         `json:"sales_rep_name,omitempty"`
	Territory             *string         `json:"territory,omitempty"`
	CustomerPONumber      *string         `json:"customer_po_number,omitempty"`
	DeliveryAddress       *string         `json:"delivery_address,omitempty"`
	ShippingTerms         *string         `json:"shipping_terms,omitempty"`
	Notes                 *string         `json:"notes,omitempty"`
	Specification         json.RawMessage `json:"specification"`
	SpecificationSnapshot json.RawMessage `json:"specification_snapshot"`
	DiscountTotal         string          `json:"discount_total"`
	OrderDiscountPercent  string          `json:"order_discount_percent"`
	SchemeCode            *string         `json:"scheme_code,omitempty"`
	SchemeDiscount        string          `json:"scheme_discount"`
	FreightTotal          string          `json:"freight_total"`
	RoundingMode          string          `json:"rounding_mode"`
	RoundOff              string          `json:"round_off"`
	ApprovalStatus        string          `json:"approval_status"`
	CreditHold            bool            `json:"credit_hold"`
	ApprovalNotes         *string         `json:"approval_notes,omitempty"`
	Revision              int             `json:"revision"`
	Version               int             `json:"version"`
	CreatedAt             time.Time       `json:"created_at"`
	UpdatedAt             time.Time       `json:"updated_at"`
	Lines                 []orderLine     `json:"lines,omitempty"`
}

const orderSelect = `
	SELECT o.id, o.order_number, o.customer_id, c.name,
	       o.received_date::text, o.promised_delivery_date::text,
	       o.status, o.priority, o.currency,
	       o.subtotal::text, o.tax_total::text, o.grand_total::text,
	       o.gsm::text, o.loop_length, o.texture, o.mill_name, o.yarn_thickness_counts,
	       o.yarn_bag_count, o.error_rate::text, o.roll_weight::text,
	       o.sales_rep_user_id::text, rep.display_name, o.territory,
	       o.customer_po_number, o.delivery_address, o.shipping_terms,
	       o.discount_total::text, o.order_discount_percent::text, o.scheme_code,
	       o.scheme_discount::text, o.freight_total::text, o.rounding_mode, o.round_off::text,
	       o.approval_status, o.credit_hold, o.approval_notes,
	       o.notes, o.specification, o.specification_snapshot, o.revision, o.version, o.created_at, o.updated_at
	FROM sales_orders o
	JOIN customers c ON c.tenant_id = o.tenant_id AND c.id = o.customer_id
	LEFT JOIN users rep ON rep.id = o.sales_rep_user_id`

func scanOrder(row rowScanner) (salesOrder, error) {
	var o salesOrder
	err := row.Scan(&o.ID, &o.OrderNumber, &o.CustomerID, &o.CustomerName,
		&o.ReceivedDate, &o.PromisedDeliveryDate, &o.Status, &o.Priority, &o.Currency,
		&o.Subtotal, &o.TaxTotal, &o.GrandTotal,
		&o.GSM, &o.LoopLength, &o.Texture, &o.MillName, &o.YarnThicknessCounts,
		&o.YarnBagCount, &o.ErrorRate, &o.RollWeight,
		&o.SalesRepID, &o.SalesRepName, &o.Territory,
		&o.CustomerPONumber, &o.DeliveryAddress, &o.ShippingTerms,
		&o.DiscountTotal, &o.OrderDiscountPercent, &o.SchemeCode,
		&o.SchemeDiscount, &o.FreightTotal, &o.RoundingMode, &o.RoundOff,
		&o.ApprovalStatus, &o.CreditHold, &o.ApprovalNotes,
		&o.Notes, &o.Specification, &o.SpecificationSnapshot,
		&o.Revision, &o.Version, &o.CreatedAt, &o.UpdatedAt)
	return o, err
}

func (a *API) loadOrderLines(ctx context.Context, tenantID, orderID string) ([]orderLine, error) {
	rows, err := a.pool.Query(ctx, `
		SELECT ol.id, ol.product_id::text, ol.variant_id::text, ol.variant_code, ol.size, ol.color,
		       ol.description, ol.quantity::text, ol.unit, ol.unit_rate::text, ol.tax_rate::text,
		       ol.discount_percent::text, ol.discount_amount::text,
		       ol.line_subtotal::text, ol.tax_amount::text, ol.line_total::text,
		       COALESCE((
		           SELECT sum(dl.quantity)
		           FROM delivery_lines dl
		           JOIN deliveries d ON d.tenant_id = dl.tenant_id AND d.id = dl.delivery_id
		           WHERE dl.tenant_id = ol.tenant_id AND dl.order_line_id = ol.id AND d.status <> 'cancelled'
		       ), 0)::text
		FROM sales_order_lines ol
		WHERE ol.tenant_id = $1 AND ol.order_id = $2
		ORDER BY ol.sort_order, ol.created_at`, tenantID, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lines []orderLine
	for rows.Next() {
		var l orderLine
		if err := rows.Scan(&l.ID, &l.ProductID, &l.VariantID, &l.VariantCode, &l.Size, &l.Color,
			&l.Description, &l.Quantity, &l.Unit, &l.UnitRate, &l.TaxRate,
			&l.DiscountPercent, &l.DiscountAmount,
			&l.LineSubtotal, &l.TaxAmount, &l.LineTotal, &l.DeliveredQuantity); err != nil {
			return nil, err
		}
		lines = append(lines, l)
	}
	return lines, rows.Err()
}

func (a *API) loadOrder(ctx context.Context, tenantID, id string) (salesOrder, error) {
	o, err := scanOrder(a.pool.QueryRow(ctx, orderSelect+`
		WHERE o.tenant_id = $1 AND o.id = $2`, tenantID, id))
	if err != nil {
		return salesOrder{}, err
	}
	o.Lines, err = a.loadOrderLines(ctx, tenantID, id)
	return o, err
}

type orderLineInput struct {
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

type orderCreateRequest struct {
	Specification        json.RawMessage  `json:"specification"`
	CustomerID           string           `json:"customer_id"`
	ReceivedDate         string           `json:"received_date"`
	PromisedDeliveryDate string           `json:"promised_delivery_date"`
	Priority             string           `json:"priority"`
	Notes                string           `json:"notes"`
	GSM                  string           `json:"gsm"`
	LoopLength           string           `json:"loop_length"`
	Texture              string           `json:"texture"`
	MillName             string           `json:"mill_name"`
	YarnThicknessCounts  string           `json:"yarn_thickness_counts"`
	YarnBagCount         string           `json:"yarn_bag_count"`
	ErrorRate            string           `json:"error_rate"`
	RollWeight           string           `json:"roll_weight"`
	SalesRepUserID       string           `json:"sales_rep_user_id"`
	Territory            string           `json:"territory"`
	CustomerPONumber     string           `json:"customer_po_number"`
	DeliveryAddress      string           `json:"delivery_address"`
	ShippingTerms        string           `json:"shipping_terms"`
	OrderDiscountPercent string           `json:"order_discount_percent"`
	SchemeCode           string           `json:"scheme_code"`
	FreightAmount        string           `json:"freight_amount"`
	RoundingMode         string           `json:"rounding_mode"`
	Lines                []orderLineInput `json:"lines"`
}

func (a *API) handleCreateOrder(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.create") {
		return
	}
	if err := a.checkUsageEntitlement(r.Context(), p.ActiveTenant.ID, metering.OrdersMonthly, 1); err != nil {
		a.fail(w, r, err)
		return
	}
	var req orderCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.CustomerID); err != nil {
		a.fail(w, r, invalid("customer_id", "INVALID", "Select a valid customer."))
		return
	}
	received, err := parseDate(req.ReceivedDate, "received_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	promised, err := parseDate(req.PromisedDeliveryDate, "promised_delivery_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if promised.Before(received) {
		a.fail(w, r, invalid("promised_delivery_date", "DATE_ORDER", "Delivery date must not precede the order received date."))
		return
	}
	if req.Priority == "" {
		req.Priority = "normal"
	}
	switch req.Priority {
	case "low", "normal", "high", "urgent":
	default:
		a.fail(w, r, invalid("priority", "INVALID", "Priority must be low, normal, high or urgent."))
		return
	}
	if len(req.Lines) == 0 || len(req.Lines) > 50 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "An order needs between 1 and 50 lines."))
		return
	}

	gsm, err := optionalDecimal(req.GSM, "gsm", decimal.Zero, decimal.NewFromInt(100000))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	errorRate, err := optionalDecimal(req.ErrorRate, "error_rate", decimal.Zero, decimal.NewFromInt(100))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rollWeight, err := optionalDecimal(req.RollWeight, "roll_weight", decimal.Zero, decimal.NewFromInt(1000000))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var yarnBagCount *int
	if raw := strings.TrimSpace(req.YarnBagCount); raw != "" {
		n, convErr := strconv.Atoi(raw)
		if convErr != nil || n < 0 {
			a.fail(w, r, invalid("yarn_bag_count", "INVALID", "Yarn bag count must be a non-negative whole number."))
			return
		}
		yarnBagCount = &n
	}
	for _, field := range []struct {
		name  string
		value string
		limit int
	}{
		{"mill_name", req.MillName, 200},
		{"yarn_thickness_counts", req.YarnThicknessCounts, 60},
		{"loop_length", req.LoopLength, 200},
		{"texture", req.Texture, 200},
		{"customer_po_number", req.CustomerPONumber, 80},
		{"shipping_terms", req.ShippingTerms, 160},
		{"delivery_address", req.DeliveryAddress, 500},
	} {
		if len(strings.TrimSpace(field.value)) > field.limit {
			a.fail(w, r, invalid(field.name, "TOO_LONG", "Value is too long."))
			return
		}
	}

	tenantID := p.ActiveTenant.ID
	if strings.TrimSpace(req.SalesRepUserID) != "" {
		if _, err := uuid.Parse(req.SalesRepUserID); err != nil {
			a.fail(w, r, invalid("sales_rep_user_id", "INVALID", "Select a valid sales representative."))
			return
		}
		var member bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM tenant_memberships
			WHERE tenant_id=$1 AND user_id=$2 AND status='active')`,
			tenantID, req.SalesRepUserID).Scan(&member); err != nil || !member {
			a.fail(w, r, invalid("sales_rep_user_id", "NOT_FOUND", "The sales representative is not an active workspace member."))
			return
		}
	}
	var customerName string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT name FROM customers WHERE tenant_id = $1 AND id = $2 AND status = 'active'`,
		tenantID, req.CustomerID).Scan(&customerName); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, invalid("customer_id", "NOT_FOUND", "Customer was not found."))
			return
		}
		a.fail(w, r, err)
		return
	}

	type computedLine struct {
		input       orderLineInput
		qty         decimal.Decimal
		rate        decimal.Decimal
		taxRate     decimal.Decimal
		discountPct decimal.Decimal
		gross       decimal.Decimal
		discount    decimal.Decimal
		taxable     decimal.Decimal
		tax         decimal.Decimal
		total       decimal.Decimal
	}
	lines := make([]computedLine, 0, len(req.Lines))
	pricingLines := make([]pricingLine, 0, len(req.Lines))
	for _, in := range req.Lines {
		snapshot, err := resolveVariantFields(r.Context(), a.pool, tenantID, in.ProductID, in.VariantID, in.Size, in.Color)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		in.ProductID, in.VariantID, in.VariantCode = snapshot.ProductID, snapshot.VariantID, snapshot.VariantCode
		in.Size, in.Color = snapshot.Size, snapshot.Color
		in.Description = strings.TrimSpace(in.Description)
		if in.Description == "" {
			in.Description = snapshot.Description
		}
		if in.Description == "" || len(in.Description) > 500 {
			a.fail(w, r, invalid("lines", "INVALID", "Each line needs a description or a selected product/variant."))
			return
		}
		if in.Unit == "" {
			in.Unit = "pcs"
		}
		if len(in.Unit) > 20 {
			a.fail(w, r, invalid("lines", "TOO_LONG", "Unit must be 20 characters or fewer."))
			return
		}
		qty, err := parseDecimal(in.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		rate, err := parseDecimal(in.UnitRate, "unit_rate", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		taxRate, err := parseDecimal(in.TaxRate, "tax_rate", decimal.Zero, decimal.NewFromInt(100), true)
		if err != nil && strings.TrimSpace(in.TaxRate) != "" {
			a.fail(w, r, err)
			return
		}
		if strings.TrimSpace(in.TaxRate) == "" {
			taxRate = decimal.Zero
			in.TaxRate = "0"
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
		taxable := gross.Sub(discount)
		tax := taxable.Mul(taxRate).Div(decimal.NewFromInt(100))
		total := taxable.Add(tax)
		pricingLines = append(pricingLines, pricingLine{Gross: gross, Discount: discount, Taxable: taxable, Tax: tax})
		lines = append(lines, computedLine{input: in, qty: qty, rate: rate, taxRate: taxRate,
			discountPct: discountPct, gross: gross, discount: discount, taxable: taxable, tax: tax, total: total})
	}
	orderDiscountPct := decimal.Zero
	if strings.TrimSpace(req.OrderDiscountPercent) != "" {
		var err error
		orderDiscountPct, err = parseDecimal(req.OrderDiscountPercent, "order_discount_percent", decimal.Zero, decimal.NewFromInt(100), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	freight := decimal.Zero
	if strings.TrimSpace(req.FreightAmount) != "" {
		var err error
		freight, err = parseDecimal(req.FreightAmount, "freight_amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	roundingMode := strings.ToLower(strings.TrimSpace(req.RoundingMode))
	if roundingMode == "" {
		roundingMode = "none"
	}
	scheme, err := a.resolveDiscountScheme(r, tenantID, req.SchemeCode)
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
	approvalStatus := "approved"
	creditHold := false
	var approvalRule bool
	_ = a.pool.QueryRow(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM order_approval_rules
		WHERE tenant_id=$1 AND active AND min_amount <= $2
		  AND (max_amount IS NULL OR max_amount >= $2))`, tenantID, grandTotal.StringFixed(4)).Scan(&approvalRule)
	if approvalRule {
		approvalStatus = "pending"
	}
	var creditLimitRaw, exposureRaw string
	_ = a.pool.QueryRow(r.Context(), `
		SELECT COALESCE(c.credit_limit,0)::text,
		       COALESCE((SELECT sum(i.grand_total + i.debit_total - i.credit_total - i.amount_paid)
		         FROM sales_invoices i WHERE i.tenant_id=c.tenant_id AND i.customer_id=c.id
		           AND i.status IN ('issued','partially_paid')),0)::text
		FROM customers c WHERE c.tenant_id=$1 AND c.id=$2`, tenantID, req.CustomerID).Scan(&creditLimitRaw, &exposureRaw)
	if decimal.RequireFromString(creditLimitRaw).GreaterThan(decimal.Zero) &&
		decimal.RequireFromString(exposureRaw).Add(grandTotal).GreaterThan(decimal.RequireFromString(creditLimitRaw)) {
		creditHold = true
		approvalStatus = "pending"
	}
	warnings := []string{}
	if strings.TrimSpace(req.CustomerPONumber) != "" {
		var existing string
		err := a.pool.QueryRow(r.Context(), `
			SELECT order_number FROM sales_orders
			WHERE tenant_id = $1 AND customer_id = $2 AND customer_po_number IS NOT NULL
			  AND lower(customer_po_number) = lower($3) AND status <> 'cancelled'
			LIMIT 1`, tenantID, req.CustomerID, strings.TrimSpace(req.CustomerPONumber)).Scan(&existing)
		if err == nil {
			warnings = append(warnings, "Customer PO "+strings.TrimSpace(req.CustomerPONumber)+" is already used on "+existing+".")
		}
	}
	if len(req.Lines) > 0 {
		var existing string
		err := a.pool.QueryRow(r.Context(), `
			SELECT o.order_number
			FROM sales_orders o
			JOIN sales_order_lines l ON l.tenant_id = o.tenant_id AND l.order_id = o.id
			WHERE o.tenant_id = $1 AND o.customer_id = $2
			  AND o.promised_delivery_date = $3
			  AND lower(l.description) = lower($4)
			  AND o.status NOT IN ('cancelled','closed')
			LIMIT 1`, tenantID, req.CustomerID, promised,
			strings.TrimSpace(req.Lines[0].Description)).Scan(&existing)
		if err == nil {
			warnings = append(warnings, "A similar order already exists for this customer on the same date: "+existing+".")
		}
	}
	specification := req.Specification
	if len(specification) == 0 {
		specification = []byte("{}")
	}

	var orderID, orderNumber string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "order", "ORD-", 5)
		if err != nil {
			return err
		}
		orderNumber = number
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO sales_orders
				(tenant_id, order_number, customer_id, received_date, promised_delivery_date,
				 status, priority, currency, subtotal, tax_total, grand_total,
				 discount_total, order_discount_percent, scheme_code, scheme_discount,
				 freight_total, rounding_mode, round_off,
				 gsm, loop_length, texture, mill_name, yarn_thickness_counts, yarn_bag_count,
				 error_rate, roll_weight, sales_rep_user_id, territory,
				 customer_po_number, delivery_address, shipping_terms, notes,
				 specification, specification_snapshot, approval_status, credit_hold, created_by, updated_by)
			VALUES ($1,$2,$3,$4,$5,'confirmed',$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,
			        $21,$22,$23,$24,$25,NULLIF($26,'')::uuid,$27,$28,$29,$30,$31,$32::jsonb,$32::jsonb,$33,$34,$35,$35)
			RETURNING id`,
			tenantID, number, req.CustomerID, received, promised, req.Priority,
			p.ActiveTenant.Currency, subtotal.StringFixed(4), taxTotal.StringFixed(4),
			grandTotal.StringFixed(4), totals.DiscountTotal.StringFixed(4), orderDiscountPct.StringFixed(4),
			nullIfEmpty(strings.ToUpper(schemeCode(req.SchemeCode))), totals.SchemeDiscount.StringFixed(4),
			freight.StringFixed(4), roundingMode, totals.RoundOff.StringFixed(4),
			gsm, nullIfEmpty(req.LoopLength), nullIfEmpty(req.Texture),
			nullIfEmpty(req.MillName), nullIfEmpty(req.YarnThicknessCounts), yarnBagCount,
			errorRate, rollWeight, req.SalesRepUserID, nullIfEmpty(req.Territory),
			nullIfEmpty(req.CustomerPONumber), nullIfEmpty(req.DeliveryAddress),
			nullIfEmpty(req.ShippingTerms), nullIfEmpty(req.Notes), string(specification),
			approvalStatus, creditHold, p.User.ID,
		).Scan(&orderID); err != nil {
			return err
		}
		for i, l := range lines {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO sales_order_lines
					(tenant_id, order_id, product_id, variant_id, variant_code, size, color,
					 description, quantity, unit, unit_rate, tax_rate,
					 discount_percent, discount_amount, line_subtotal, tax_amount, line_total, sort_order)
				VALUES ($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,NULLIF($5,''),
				        NULLIF($6,''),NULLIF($7,''),$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
				tenantID, orderID, l.input.ProductID, l.input.VariantID, l.input.VariantCode,
				l.input.Size, l.input.Color, l.input.Description, l.qty.String(), l.input.Unit,
				l.rate.String(), l.taxRate.String(), l.discountPct.StringFixed(4),
				l.discount.StringFixed(4), l.gross.StringFixed(4),
				l.tax.StringFixed(4), l.total.StringFixed(4), i,
			); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, 'order.created', 'sales_order', $2, $3)`,
			tenantID, orderID, map[string]any{
				"order_id": orderID, "order_number": orderNumber, "customer_id": req.CustomerID,
				"promised_delivery_date": promised.Format("2006-01-02"),
			}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "order.created", EntityType: "sales_order", EntityID: &orderID,
			After: map[string]any{"order_number": orderNumber, "customer_id": req.CustomerID,
				"grand_total": grandTotal.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}

	order, err := a.loadOrder(r.Context(), tenantID, orderID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var meta map[string]any
	if len(warnings) > 0 {
		meta = map[string]any{"warnings": warnings}
	}
	writeData(w, http.StatusCreated, order, meta)
}

func (a *API) handleListOrders(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.view") {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	customerID := strings.TrimSpace(r.URL.Query().Get("customer_id"))
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	late := r.URL.Query().Get("late") == "true"
	limit, err := parseLimit(r.URL.Query().Get("limit"), 50)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var cursorTime *time.Time
	var cursorID *string
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		t, id, err := decodePageCursor(raw)
		if err != nil {
			a.fail(w, r, invalid("cursor", "INVALID", "Cursor is invalid."))
			return
		}
		cursorTime, cursorID = &t, &id
	}

	rows, err := a.pool.Query(r.Context(), orderSelect+`
		WHERE o.tenant_id = $1
		  AND ($2 = '' OR o.status = $2)
		  AND (NULLIF($3,'')::uuid IS NULL OR o.customer_id = NULLIF($3,'')::uuid)
		  AND (NULLIF($4,'')::date IS NULL OR o.received_date >= NULLIF($4,'')::date)
		  AND (NULLIF($5,'')::date IS NULL OR o.received_date <= NULLIF($5,'')::date)
		  AND (NOT $6 OR (o.promised_delivery_date < CURRENT_DATE AND o.status NOT IN ('delivered','cancelled','closed')))
		  AND ($7::timestamptz IS NULL OR (o.created_at, o.id) < ($7::timestamptz, $8::uuid))
		ORDER BY o.created_at DESC, o.id DESC
		LIMIT $9`,
		p.ActiveTenant.ID, status, customerID, from, to, late, cursorTime, cursorID, limit+1)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	orders := []salesOrder{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		orders = append(orders, o)
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	meta := map[string]any{"limit": limit, "next_cursor": nil}
	if len(orders) > limit {
		last := orders[limit-1]
		orders = orders[:limit]
		meta["next_cursor"] = encodePageCursor(last.CreatedAt, last.ID)
	}
	writeData(w, http.StatusOK, orders, meta)
}

func (a *API) handleGetOrder(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	o, err := a.loadOrder(r.Context(), p.ActiveTenant.ID, id)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, o, nil)
}

type rescheduleRequest struct {
	PromisedDeliveryDate string `json:"promised_delivery_date"`
	Reason               string `json:"reason"`
}

func (a *API) handleRescheduleOrder(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req rescheduleRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	newDate, err := parseDate(req.PromisedDeliveryDate, "promised_delivery_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID

	var oldDate string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var received time.Time
		var status string
		if err := tx.QueryRow(r.Context(), `
			SELECT received_date, promised_delivery_date::text, status FROM sales_orders
			WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, tenantID, id).Scan(&received, &oldDate, &status); err != nil {
			return err
		}
		if status == "delivered" || status == "cancelled" || status == "closed" {
			return invalid("status", "INVALID_STATE", "A completed or cancelled order cannot be rescheduled.")
		}
		if newDate.Before(received) {
			return invalid("promised_delivery_date", "DATE_ORDER", "Delivery date must not precede the order received date.")
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE sales_orders SET promised_delivery_date = $3, version = version + 1, updated_by = $4
			WHERE tenant_id = $1 AND id = $2`, tenantID, id, newDate, p.User.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, 'order.delivery_date_changed', 'sales_order', $2, $3)`,
			tenantID, id, map[string]any{"order_id": id, "old_date": oldDate, "new_date": newDate.Format("2006-01-02")}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "order.delivery_date_changed", EntityType: "sales_order", EntityID: &id,
			Before: map[string]any{"promised_delivery_date": oldDate},
			After:  map[string]any{"promised_delivery_date": newDate.Format("2006-01-02")},
			Reason: req.Reason, CorrelationID: correlationID(r.Context()),
		})
	})
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	o, err := a.loadOrder(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, o, nil)
}

type orderActionRequest struct {
	Reason string `json:"reason"`
}

func (a *API) handleCancelOrder(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req orderActionRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	reason, err := validateCancellationReason(req.Reason)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		_, _, err := cancelOrderTx(r.Context(), tx, tenantID, p.User.ID, id, reason, correlationID(r.Context()))
		return err
	})
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	o, err := a.loadOrder(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, o, nil)
}

// ---------------------------------------------------------------------------
// Calendar projection
// ---------------------------------------------------------------------------

type calendarEvent struct {
	ID           string `json:"id"`
	Type         string `json:"type"`
	Date         string `json:"date"`
	Title        string `json:"title"`
	OrderID      string `json:"order_id"`
	OrderNumber  string `json:"order_number"`
	CustomerName string `json:"customer_name"`
	Status       string `json:"status"`
	Priority     string `json:"priority"`
	Amount       string `json:"amount"`
	DeliveryID   string `json:"delivery_id,omitempty"`
	Overdue      bool   `json:"overdue"`
	Source       string `json:"source,omitempty"`
	Description  string `json:"description,omitempty"`
}

func (a *API) handleCalendarEvents(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "calendar.view") {
		return
	}
	fromRaw := r.URL.Query().Get("from")
	toRaw := r.URL.Query().Get("to")
	from, err := parseDate(fromRaw, "from")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	to, err := parseDate(toRaw, "to")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if to.Before(from) || to.Sub(from) > 366*24*time.Hour {
		a.fail(w, r, invalid("to", "OUT_OF_RANGE", "Calendar range must be at most 366 days."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var events []calendarEvent

	orderRows, err := a.pool.Query(r.Context(), `
		SELECT o.id, o.order_number, c.name, o.status, o.priority, o.grand_total::text,
		       o.received_date::text, o.promised_delivery_date::text
		FROM sales_orders o
		JOIN customers c ON c.tenant_id = o.tenant_id AND c.id = o.customer_id
		WHERE o.tenant_id = $1
		  AND (o.received_date BETWEEN $2 AND $3 OR o.promised_delivery_date BETWEEN $2 AND $3)
		ORDER BY o.received_date`, tenantID, from, to)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer orderRows.Close()
	today := time.Now().Format("2006-01-02")
	for orderRows.Next() {
		var id, number, customer, status, priority, amount, received, promised string
		if err := orderRows.Scan(&id, &number, &customer, &status, &priority, &amount, &received, &promised); err != nil {
			a.fail(w, r, err)
			return
		}
		if received >= from.Format("2006-01-02") && received <= to.Format("2006-01-02") {
			events = append(events, calendarEvent{
				ID: "order-received-" + id, Type: "order_received", Date: received,
				Title: "Order " + number + " received", OrderID: id, OrderNumber: number,
				CustomerName: customer, Status: status, Priority: priority, Amount: amount,
			})
		}
		if promised >= from.Format("2006-01-02") && promised <= to.Format("2006-01-02") {
			events = append(events, calendarEvent{
				ID: "order-promised-" + id, Type: "delivery_due", Date: promised,
				Title: "Delivery due · " + number, OrderID: id, OrderNumber: number,
				CustomerName: customer, Status: status, Priority: priority, Amount: amount,
				Overdue: promised < today && status != "delivered" && status != "cancelled" && status != "closed",
			})
		}
	}
	if err := orderRows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}

	deliveryRows, err := a.pool.Query(r.Context(), `
		SELECT d.id, d.delivery_number, d.delivery_date::text, d.status,
		       o.id, o.order_number, c.name, o.priority
		FROM deliveries d
		JOIN sales_orders o ON o.tenant_id = d.tenant_id AND o.id = d.order_id
		JOIN customers c ON c.tenant_id = o.tenant_id AND c.id = o.customer_id
		WHERE d.tenant_id = $1 AND d.delivery_date BETWEEN $2 AND $3
		ORDER BY d.delivery_date`, tenantID, from, to)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer deliveryRows.Close()
	for deliveryRows.Next() {
		var id, number, date, status, orderID, orderNumber, customer, priority string
		if err := deliveryRows.Scan(&id, &number, &date, &status, &orderID, &orderNumber, &customer, &priority); err != nil {
			a.fail(w, r, err)
			return
		}
		events = append(events, calendarEvent{
			ID: "delivery-" + id, Type: "delivery", Date: date, Title: "Delivery " + number,
			OrderID: orderID, OrderNumber: orderNumber, CustomerName: customer,
			Status: status, Priority: priority, DeliveryID: id,
		})
	}
	localRows, err := a.pool.Query(r.Context(), `
		SELECT id, title, description, event_date::text, source
		FROM calendar_local_events
		WHERE tenant_id=$1 AND event_date BETWEEN $2 AND $3
		ORDER BY event_date`, tenantID, from, to)
	if err == nil {
		defer localRows.Close()
		for localRows.Next() {
			var id, title, description, date, source string
			if err := localRows.Scan(&id, &title, &description, &date, &source); err != nil {
				a.fail(w, r, err)
				return
			}
			events = append(events, calendarEvent{
				ID: "calendar-" + id, Type: "calendar", Date: date, Title: title,
				Status: source, Source: source, Description: description,
			})
		}
	}
	if events == nil {
		events = []calendarEvent{}
	}
	writeData(w, http.StatusOK, events, map[string]any{"from": from.Format("2006-01-02"), "to": to.Format("2006-01-02")})
}

// ---------------------------------------------------------------------------
// Dashboard
// ---------------------------------------------------------------------------

func (a *API) handleDashboardSummary(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dashboard.view") {
		return
	}
	tenantID := p.ActiveTenant.ID
	cacheKey := "tenant:" + tenantID + ":dashboard:summary"
	if a.serveCached(w, r, cacheKey) {
		return
	}
	var (
		customers, openOrders, overdueOrders, dueSoon, overdueInvoices, openInvoices int
		outstanding, receivedThisMonth, invoicedThisMonth, pipelineValue             string
	)
	err := a.pool.QueryRow(r.Context(), `
		SELECT
			(SELECT count(*) FROM customers WHERE tenant_id = $1 AND status = 'active'),
			(SELECT count(*) FROM sales_orders WHERE tenant_id = $1 AND status NOT IN ('delivered','cancelled','closed')),
			(SELECT count(*) FROM sales_orders WHERE tenant_id = $1 AND promised_delivery_date < CURRENT_DATE
				AND status NOT IN ('delivered','cancelled','closed')),
			(SELECT count(*) FROM sales_orders WHERE tenant_id = $1 AND promised_delivery_date BETWEEN CURRENT_DATE AND CURRENT_DATE + 7
				AND status NOT IN ('delivered','cancelled','closed')),
			(SELECT count(*) FROM sales_invoices WHERE tenant_id = $1 AND status IN ('issued','partially_paid')
				AND due_date < CURRENT_DATE AND (grand_total + debit_total - credit_total) > amount_paid),
			(SELECT count(*) FROM sales_invoices WHERE tenant_id = $1 AND status IN ('issued','partially_paid')),
			(SELECT COALESCE(sum(grand_total + debit_total - credit_total - amount_paid),0)::text FROM sales_invoices
				WHERE tenant_id = $1 AND status IN ('issued','partially_paid')),
			(SELECT COALESCE(sum(amount),0)::text FROM customer_receipts
				WHERE tenant_id = $1 AND status = 'posted' AND receipt_date >= date_trunc('month', CURRENT_DATE)),
			(SELECT COALESCE(sum(grand_total),0)::text FROM sales_invoices
				WHERE tenant_id = $1 AND status <> 'draft' AND status <> 'void' AND invoice_date >= date_trunc('month', CURRENT_DATE)),
			(SELECT COALESCE(sum(grand_total),0)::text FROM sales_orders
				WHERE tenant_id = $1 AND status NOT IN ('delivered','cancelled','closed'))
	`, tenantID).Scan(&customers, &openOrders, &overdueOrders, &dueSoon, &overdueInvoices,
		&openInvoices, &outstanding, &receivedThisMonth, &invoicedThisMonth, &pipelineValue)
	if err != nil {
		a.fail(w, r, err)
		return
	}

	type dashboardSalesDay struct {
		Date      string `json:"date"`
		NetSales  string `json:"net_sales"`
		Invoices  int    `json:"invoices"`
		Customers int    `json:"customers"`
	}
	salesByDay := make([]dashboardSalesDay, 0, 7)
	dayRows, err := a.pool.Query(r.Context(), `
		SELECT d::date::text,
		       COALESCE(sum(i.grand_total + i.debit_total - i.credit_total), 0)::text,
		       count(i.id),
		       count(DISTINCT i.customer_id)
		FROM generate_series(CURRENT_DATE - INTERVAL '6 days', CURRENT_DATE, INTERVAL '1 day') AS d
		LEFT JOIN sales_invoices i
		       ON i.tenant_id = $1 AND i.invoice_date = d::date AND i.status NOT IN ('draft','void')
		GROUP BY d
		ORDER BY d`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for dayRows.Next() {
		var day dashboardSalesDay
		var net string
		if err := dayRows.Scan(&day.Date, &net, &day.Invoices, &day.Customers); err != nil {
			dayRows.Close()
			a.fail(w, r, err)
			return
		}
		day.NetSales = moneyString(decimal.RequireFromString(net))
		salesByDay = append(salesByDay, day)
	}
	dayRows.Close()
	if err := dayRows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}

	type dashboardStage struct {
		Status string `json:"status"`
		Value  string `json:"value"`
		Orders int    `json:"orders"`
	}
	salesByStatus := []dashboardStage{}
	stageRows, err := a.pool.Query(r.Context(), `
		SELECT status, COALESCE(sum(grand_total), 0)::text, count(*)
		FROM sales_orders
		WHERE tenant_id = $1 AND status <> 'cancelled'
		GROUP BY status
		ORDER BY sum(grand_total) DESC, status`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for stageRows.Next() {
		var stage dashboardStage
		var value string
		if err := stageRows.Scan(&stage.Status, &value, &stage.Orders); err != nil {
			stageRows.Close()
			a.fail(w, r, err)
			return
		}
		stage.Value = moneyString(decimal.RequireFromString(value))
		salesByStatus = append(salesByStatus, stage)
	}
	stageRows.Close()
	if err := stageRows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}

	// Insight metrics: growth, efficiency and receivables health.
	var (
		lastMonthInvoiced, avgOrderValue, receipts90, invoiced90 string
		productionInput, productionReject, overdueAmount         string
		orders90, deliveries90, onTime90, invoicedCustomers90    int
		repeatCustomers90                                        int
	)
	err = a.pool.QueryRow(r.Context(), `
		SELECT
			(SELECT COALESCE(sum(grand_total),0)::text FROM sales_invoices
				WHERE tenant_id = $1 AND status NOT IN ('draft','void')
				AND invoice_date >= date_trunc('month', CURRENT_DATE) - INTERVAL '1 month'
				AND invoice_date < date_trunc('month', CURRENT_DATE)),
			(SELECT COALESCE(avg(grand_total),0)::text FROM sales_orders
				WHERE tenant_id = $1 AND status <> 'cancelled' AND received_date >= CURRENT_DATE - 90),
			(SELECT count(*) FROM sales_orders
				WHERE tenant_id = $1 AND status <> 'cancelled' AND received_date >= CURRENT_DATE - 90),
			(SELECT count(*) FROM deliveries d
				JOIN sales_orders o ON o.tenant_id = d.tenant_id AND o.id = d.order_id
				WHERE d.tenant_id = $1 AND d.status = 'delivered' AND d.delivery_date >= CURRENT_DATE - 90),
			(SELECT count(*) FROM deliveries d
				JOIN sales_orders o ON o.tenant_id = d.tenant_id AND o.id = d.order_id
				WHERE d.tenant_id = $1 AND d.status = 'delivered' AND d.delivery_date >= CURRENT_DATE - 90
				AND d.delivery_date <= o.promised_delivery_date),
			(SELECT COALESCE(sum(amount),0)::text FROM customer_receipts
				WHERE tenant_id = $1 AND status = 'posted' AND receipt_date >= CURRENT_DATE - 90),
			(SELECT COALESCE(sum(grand_total),0)::text FROM sales_invoices
				WHERE tenant_id = $1 AND status NOT IN ('draft','void') AND invoice_date >= CURRENT_DATE - 90),
			(SELECT count(DISTINCT customer_id) FROM sales_invoices
				WHERE tenant_id = $1 AND status NOT IN ('draft','void') AND invoice_date >= CURRENT_DATE - 90),
			(SELECT count(*) FROM (
				SELECT customer_id FROM sales_invoices
				WHERE tenant_id = $1 AND status NOT IN ('draft','void') AND invoice_date >= CURRENT_DATE - 90
				GROUP BY customer_id HAVING count(*) > 1) repeaters),
			(SELECT COALESCE(sum(input_quantity),0)::text FROM production_entries
				WHERE tenant_id = $1 AND status = 'posted' AND production_date >= CURRENT_DATE - 30),
			(SELECT COALESCE(sum(reject_quantity),0)::text FROM production_entries
				WHERE tenant_id = $1 AND status = 'posted' AND production_date >= CURRENT_DATE - 30),
			(SELECT COALESCE(sum(grand_total + debit_total - credit_total - amount_paid),0)::text
				FROM sales_invoices
				WHERE tenant_id = $1 AND status IN ('issued','partially_paid') AND due_date < CURRENT_DATE)
	`, tenantID).Scan(&lastMonthInvoiced, &avgOrderValue, &orders90, &deliveries90, &onTime90,
		&receipts90, &invoiced90, &invoicedCustomers90, &repeatCustomers90,
		&productionInput, &productionReject, &overdueAmount)
	if err != nil {
		a.fail(w, r, err)
		return
	}

	insights := map[string]any{
		"last_month_invoiced":             moneyString(decimal.RequireFromString(lastMonthInvoiced)),
		"revenue_growth_percent":          growthPercent(decimal.RequireFromString(invoicedThisMonth), decimal.RequireFromString(lastMonthInvoiced)),
		"average_order_value":             moneyString(decimal.RequireFromString(avgOrderValue)),
		"orders_last_90_days":             orders90,
		"deliveries_last_90_days":         deliveries90,
		"on_time_delivery_percent":        ratioPercent(float64(onTime90), float64(deliveries90)),
		"collection_rate_percent":         ratioPercent(decimalRatio(receipts90, invoiced90)),
		"invoiced_last_90_days":           moneyString(decimal.RequireFromString(invoiced90)),
		"received_last_90_days":           moneyString(decimal.RequireFromString(receipts90)),
		"days_sales_outstanding":          daysSalesOutstanding(outstanding, invoiced90),
		"repeat_customer_percent":         ratioPercent(float64(repeatCustomers90), float64(invoicedCustomers90)),
		"invoiced_customers_last_90_days": invoicedCustomers90,
		"reject_rate_percent":             ratioPercent(decimalRatio(productionReject, productionInput)),
		"production_input_last_30_days":   moneyString(decimal.RequireFromString(productionInput)),
		"overdue_amount":                  moneyString(decimal.RequireFromString(overdueAmount)),
	}

	type dashboardTopCustomer struct {
		CustomerID string `json:"customer_id"`
		Name       string `json:"name"`
		Revenue    string `json:"revenue"`
		Invoices   int    `json:"invoices"`
	}
	topCustomers := []dashboardTopCustomer{}
	customerRows, err := a.pool.Query(r.Context(), `
		SELECT customer_id::text, customer_name,
		       sum(grand_total + debit_total - credit_total)::text, count(*)
		FROM sales_invoices
		WHERE tenant_id = $1 AND status NOT IN ('draft','void') AND invoice_date >= CURRENT_DATE - 90
		GROUP BY customer_id, customer_name
		ORDER BY sum(grand_total + debit_total - credit_total) DESC, customer_name
		LIMIT 5`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for customerRows.Next() {
		var top dashboardTopCustomer
		var revenue string
		if err := customerRows.Scan(&top.CustomerID, &top.Name, &revenue, &top.Invoices); err != nil {
			customerRows.Close()
			a.fail(w, r, err)
			return
		}
		top.Revenue = moneyString(decimal.RequireFromString(revenue))
		topCustomers = append(topCustomers, top)
	}
	customerRows.Close()
	if err := customerRows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	insights["top_customers"] = topCustomers

	type dashboardAgingBucket struct {
		Bucket   string `json:"bucket"`
		Amount   string `json:"amount"`
		Invoices int    `json:"invoices"`
	}
	agingBuckets := []dashboardAgingBucket{
		{Bucket: "current"},
		{Bucket: "1-15"},
		{Bucket: "16-30"},
		{Bucket: "31-60"},
		{Bucket: "60+"},
	}
	agingRows, err := a.pool.Query(r.Context(), `
		SELECT bucket, COALESCE(sum(outstanding),0)::text, count(*)
		FROM (
			SELECT CASE
				WHEN due_date >= CURRENT_DATE THEN 'current'
				WHEN due_date >= CURRENT_DATE - 15 THEN '1-15'
				WHEN due_date >= CURRENT_DATE - 30 THEN '16-30'
				WHEN due_date >= CURRENT_DATE - 60 THEN '31-60'
				ELSE '60+' END AS bucket,
				grand_total + debit_total - credit_total - amount_paid AS outstanding
			FROM sales_invoices
			WHERE tenant_id = $1 AND status IN ('issued','partially_paid')
				AND (grand_total + debit_total - credit_total - amount_paid) > 0
		) open_invoices
		GROUP BY bucket`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	agingAmounts := map[string]decimal.Decimal{}
	agingCounts := map[string]int{}
	for agingRows.Next() {
		var bucket, amount string
		var invoices int
		if err := agingRows.Scan(&bucket, &amount, &invoices); err != nil {
			agingRows.Close()
			a.fail(w, r, err)
			return
		}
		agingAmounts[bucket] = decimal.RequireFromString(amount)
		agingCounts[bucket] = invoices
	}
	agingRows.Close()
	if err := agingRows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	for i := range agingBuckets {
		amount, ok := agingAmounts[agingBuckets[i].Bucket]
		if !ok {
			amount = decimal.Zero
		}
		agingBuckets[i].Amount = moneyString(amount)
		agingBuckets[i].Invoices = agingCounts[agingBuckets[i].Bucket]
	}
	insights["receivables_aging"] = agingBuckets

	a.writeCachedJSON(w, r, cacheKey, http.StatusOK, map[string]any{
		"customers":           customers,
		"open_orders":         openOrders,
		"overdue_orders":      overdueOrders,
		"due_soon_orders":     dueSoon,
		"open_invoices":       openInvoices,
		"overdue_invoices":    overdueInvoices,
		"outstanding":         moneyString(decimal.RequireFromString(outstanding)),
		"received_this_month": moneyString(decimal.RequireFromString(receivedThisMonth)),
		"invoiced_this_month": moneyString(decimal.RequireFromString(invoicedThisMonth)),
		"pipeline_value":      moneyString(decimal.RequireFromString(pipelineValue)),
		"sales_by_day":        salesByDay,
		"sales_by_status":     salesByStatus,
		"insights":            insights,
	}, nil)
}

// ratioPercent returns a one-decimal percentage, guarding against division by zero.
func ratioPercent(numerator, denominator float64) float64 {
	if denominator <= 0 || numerator <= 0 {
		return 0
	}
	return math.Round(numerator/denominator*1000) / 10
}

// growthPercent returns the percentage change between two invoiced totals.
func growthPercent(current, previous decimal.Decimal) float64 {
	if previous.IsZero() {
		return 0
	}
	change, _ := current.Sub(previous).Div(previous).Mul(decimal.NewFromInt(100)).Float64()
	return math.Round(change*10) / 10
}

// decimalRatio converts two decimal totals into a float ratio numerator.
func decimalRatio(numerator, denominator string) (float64, float64) {
	return decimal.RequireFromString(numerator).InexactFloat64(), decimal.RequireFromString(denominator).InexactFloat64()
}

// daysSalesOutstanding estimates how many days of billing are still uncollected.
func daysSalesOutstanding(outstanding, invoiced90 string) int {
	billed := decimal.RequireFromString(invoiced90)
	if !billed.IsPositive() {
		return 0
	}
	open := decimal.RequireFromString(outstanding)
	days, _ := open.Div(billed.Div(decimal.NewFromInt(90))).Float64()
	if days <= 0 {
		return 0
	}
	return int(math.Round(days))
}

// decodeOptionalJSON tolerates an empty body for action endpoints.
func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.ContentLength == 0 {
		return nil
	}
	return decodeJSON(w, r, dst)
}
