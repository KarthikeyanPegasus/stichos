package httpapi

import (
	"net/http"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

type supplierScorecard struct {
	ID             string
	Code           string
	Name           string
	Orders         int
	OTIFOrders     int
	OTIFPercent    decimal.Decimal
	ReceivedQty    decimal.Decimal
	RejectedQty    decimal.Decimal
	RejectionPct   decimal.Decimal
	AvgLeadDays    decimal.Decimal
	CurrentPrice   decimal.Decimal
	PreviousPrice  decimal.Decimal
	PriceChangePct decimal.Decimal
	OpenOrders     int
	OpenValue      decimal.Decimal
	Score          decimal.Decimal
	Grade          string
	Monthly        []map[string]any
}

func (a *API) handleSupplierScorecards(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	from, _ := time.Parse("2006-01-02", rg.From)
	to, _ := time.Parse("2006-01-02", rg.To)
	if to.Before(from) {
		a.fail(w, r, invalid("to", "OUT_OF_RANGE", "End date must be after the start date."))
		return
	}
	days := int(to.Sub(from).Hours()/24) + 1
	prevFrom := from.AddDate(0, 0, -days)
	prevTo := from.AddDate(0, 0, -1)
	tenantID := p.ActiveTenant.ID

	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name FROM suppliers
		WHERE tenant_id=$1 AND status='active' ORDER BY name`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	type supplier struct{ id, code, name string }
	suppliers := []supplier{}
	for rows.Next() {
		var s supplier
		if err := rows.Scan(&s.id, &s.code, &s.name); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		suppliers = append(suppliers, s)
	}
	rows.Close()

	out := []map[string]any{}
	for _, s := range suppliers {
		card, err := a.buildSupplierScorecard(r, tenantID, s.id, s.code, s.name, rg.From, rg.To,
			prevFrom.Format("2006-01-02"), prevTo.Format("2006-01-02"))
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{
			"supplier_id": card.ID, "code": card.Code, "name": card.Name,
			"orders": card.Orders, "otif_orders": card.OTIFOrders,
			"otif_percent":         card.OTIFPercent.StringFixed(2),
			"received_quantity":    card.ReceivedQty.StringFixed(2),
			"rejected_quantity":    card.RejectedQty.StringFixed(2),
			"rejection_percent":    card.RejectionPct.StringFixed(2),
			"avg_lead_days":        card.AvgLeadDays.StringFixed(1),
			"current_price":        card.CurrentPrice.StringFixed(2),
			"previous_price":       card.PreviousPrice.StringFixed(2),
			"price_change_percent": card.PriceChangePct.StringFixed(2),
			"open_orders":          card.OpenOrders, "open_value": card.OpenValue.StringFixed(2),
			"score": card.Score.StringFixed(1), "grade": card.Grade, "monthly_prices": card.Monthly,
		})
	}
	writeData(w, http.StatusOK, map[string]any{"from": rg.From, "to": rg.To, "suppliers": out}, nil)
}

func (a *API) buildSupplierScorecard(r *http.Request, tenantID, supplierID, code, name, from, to, prevFrom, prevTo string) (supplierScorecard, error) {
	card := supplierScorecard{ID: supplierID, Code: code, Name: name, Monthly: []map[string]any{}}
	rows, err := a.pool.Query(r.Context(), `
		SELECT po.id, po.expected_date::text,
		       COALESCE(sum(pol.quantity),0)::text,
		       COALESCE(sum(grl.accepted_quantity),0)::text,
		       MIN(gr.received_date)::text
		FROM purchase_orders po
		JOIN purchase_order_lines pol ON pol.tenant_id=po.tenant_id AND pol.purchase_order_id=po.id
		LEFT JOIN goods_receipts gr ON gr.tenant_id=po.tenant_id AND gr.purchase_order_id=po.id AND gr.status='posted'
		LEFT JOIN goods_receipt_lines grl ON grl.tenant_id=po.tenant_id AND grl.goods_receipt_id=gr.id
		  AND grl.purchase_order_line_id=pol.id
		WHERE po.tenant_id=$1 AND po.supplier_id=$2 AND po.order_date BETWEEN $3 AND $4
		  AND po.status NOT IN ('draft','cancelled')
		GROUP BY po.id, po.expected_date`, tenantID, supplierID, from, to)
	if err != nil {
		return card, err
	}
	leadTotal := decimal.Zero
	leadCount := 0
	for rows.Next() {
		var poID, expected string
		var orderedRaw, acceptedRaw string
		var firstReceipt *string
		if err := rows.Scan(&poID, &expected, &orderedRaw, &acceptedRaw, &firstReceipt); err != nil {
			rows.Close()
			return card, err
		}
		card.Orders++
		ordered := decimal.RequireFromString(orderedRaw)
		accepted := decimal.RequireFromString(acceptedRaw)
		if firstReceipt != nil && *firstReceipt != "" && ordered.GreaterThan(decimal.Zero) {
			onTime := *firstReceipt <= expected
			inFull := accepted.GreaterThanOrEqual(ordered.Mul(decimal.NewFromFloat(0.999)))
			if onTime && inFull {
				card.OTIFOrders++
			}
			var orderDate string
			_ = a.pool.QueryRow(r.Context(), `SELECT order_date::text FROM purchase_orders WHERE tenant_id=$1 AND id=$2`,
				tenantID, poID).Scan(&orderDate)
			if orderDate != "" {
				o, err1 := time.Parse("2006-01-02", orderDate)
				received, err2 := time.Parse("2006-01-02", *firstReceipt)
				if err1 == nil && err2 == nil {
					leadTotal = leadTotal.Add(decimal.NewFromInt(int64(received.Sub(o).Hours() / 24)))
					leadCount++
				}
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return card, err
	}
	if card.Orders > 0 {
		card.OTIFPercent = decimal.NewFromInt(int64(card.OTIFOrders)).
			Div(decimal.NewFromInt(int64(card.Orders))).Mul(decimal.NewFromInt(100))
	}
	if leadCount > 0 {
		card.AvgLeadDays = leadTotal.Div(decimal.NewFromInt(int64(leadCount)))
	}

	var receivedRaw, rejectedRaw string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT COALESCE(sum(grl.received_quantity),0)::text, COALESCE(sum(grl.rejected_quantity),0)::text
		FROM goods_receipt_lines grl
		JOIN goods_receipts gr ON gr.tenant_id=grl.tenant_id AND gr.id=grl.goods_receipt_id
		WHERE gr.tenant_id=$1 AND gr.supplier_id=$2 AND gr.status='posted'
		  AND gr.received_date BETWEEN $3 AND $4`, tenantID, supplierID, from, to).
		Scan(&receivedRaw, &rejectedRaw); err != nil {
		return card, err
	}
	card.ReceivedQty = decimal.RequireFromString(receivedRaw)
	card.RejectedQty = decimal.RequireFromString(rejectedRaw)
	if card.ReceivedQty.GreaterThan(decimal.Zero) {
		card.RejectionPct = card.RejectedQty.Div(card.ReceivedQty).Mul(decimal.NewFromInt(100))
	}

	priceQuery := func(start, end string) (decimal.Decimal, error) {
		var raw string
		err := a.pool.QueryRow(r.Context(), `
			SELECT COALESCE(sum(grl.unit_cost * grl.received_quantity) /
			       NULLIF(sum(grl.received_quantity),0),0)::text
			FROM goods_receipt_lines grl
			JOIN goods_receipts gr ON gr.tenant_id=grl.tenant_id AND gr.id=grl.goods_receipt_id
			WHERE gr.tenant_id=$1 AND gr.supplier_id=$2 AND gr.status='posted'
			  AND gr.received_date BETWEEN $3 AND $4`, tenantID, supplierID, start, end).Scan(&raw)
		return decimal.RequireFromString(raw), err
	}
	if card.CurrentPrice, err = priceQuery(from, to); err != nil {
		return card, err
	}
	if card.PreviousPrice, err = priceQuery(prevFrom, prevTo); err != nil {
		return card, err
	}
	if card.PreviousPrice.GreaterThan(decimal.Zero) {
		card.PriceChangePct = card.CurrentPrice.Sub(card.PreviousPrice).
			Div(card.PreviousPrice).Mul(decimal.NewFromInt(100))
	}

	monthlyRows, err := a.pool.Query(r.Context(), `
		SELECT to_char(gr.received_date,'YYYY-MM'),
		       (sum(grl.unit_cost * grl.received_quantity) / NULLIF(sum(grl.received_quantity),0))::text,
		       sum(grl.received_quantity)::text
		FROM goods_receipt_lines grl
		JOIN goods_receipts gr ON gr.tenant_id=grl.tenant_id AND gr.id=grl.goods_receipt_id
		WHERE gr.tenant_id=$1 AND gr.supplier_id=$2 AND gr.status='posted'
		  AND gr.received_date BETWEEN $3 AND $4
		GROUP BY 1 ORDER BY 1`, tenantID, supplierID, from, to)
	if err != nil {
		return card, err
	}
	for monthlyRows.Next() {
		var month, price, qty string
		if err := monthlyRows.Scan(&month, &price, &qty); err != nil {
			monthlyRows.Close()
			return card, err
		}
		card.Monthly = append(card.Monthly, map[string]any{"month": month,
			"avg_price": decimal.RequireFromString(price).StringFixed(2), "quantity": qty})
	}
	monthlyRows.Close()

	if err := a.pool.QueryRow(r.Context(), `
		SELECT count(*), COALESCE(sum(grand_total),0)::text FROM purchase_orders
		WHERE tenant_id=$1 AND supplier_id=$2
		  AND status IN ('approved','sent','partially_received')`, tenantID, supplierID).
		Scan(&card.OpenOrders, &receivedRaw); err != nil {
		return card, err
	}
	card.OpenValue = decimal.RequireFromString(receivedRaw)

	acceptance := decimal.NewFromInt(100).Sub(card.RejectionPct)
	if acceptance.LessThan(decimal.Zero) {
		acceptance = decimal.Zero
	}
	stability := decimal.NewFromInt(100).Sub(card.PriceChangePct.Abs().Mul(decimal.NewFromInt(2)))
	if stability.LessThan(decimal.Zero) {
		stability = decimal.Zero
	}
	if stability.GreaterThan(decimal.NewFromInt(100)) {
		stability = decimal.NewFromInt(100)
	}
	card.Score = card.OTIFPercent.Mul(decimal.NewFromFloat(0.6)).
		Add(acceptance.Mul(decimal.NewFromFloat(0.25))).
		Add(stability.Mul(decimal.NewFromFloat(0.15)))
	switch {
	case card.Orders == 0 && card.ReceivedQty.IsZero():
		card.Grade = "no data"
	case card.Score.GreaterThanOrEqual(decimal.NewFromInt(90)):
		card.Grade = "A"
	case card.Score.GreaterThanOrEqual(decimal.NewFromInt(75)):
		card.Grade = "B"
	case card.Score.GreaterThanOrEqual(decimal.NewFromInt(60)):
		card.Grade = "C"
	default:
		card.Grade = "D"
	}
	return card, nil
}
