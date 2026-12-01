package httpapi

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

type supplierDuplicateWarning struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Code      string `json:"code"`
	MatchedOn string `json:"matched_on"`
}

func (a *API) supplierDuplicateWarnings(r *http.Request, tenantID, name, phone, gstin string) ([]supplierDuplicateWarning, error) {
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, name, code
		FROM suppliers
		WHERE tenant_id=$1 AND status='active' AND (
			lower(trim(name)) = lower(trim($2))
			OR ($3 <> '' AND regexp_replace(COALESCE(phone,''), '[^0-9]', '', 'g') = regexp_replace($3, '[^0-9]', '', 'g'))
			OR ($4 <> '' AND upper(COALESCE(gstin,'')) = upper($4))
		)
		ORDER BY name LIMIT 5`, tenantID, name, phone, gstin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []supplierDuplicateWarning{}
	for rows.Next() {
		var w supplierDuplicateWarning
		if err := rows.Scan(&w.ID, &w.Name, &w.Code); err != nil {
			return nil, err
		}
		switch {
		case gstin != "":
			w.MatchedOn = "gstin"
		case phone != "":
			w.MatchedOn = "phone"
		default:
			w.MatchedOn = "name"
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (a *API) handleSupplierHistory(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "suppliers.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	s, err := scanSupplier(a.pool.QueryRow(r.Context(), `
		SELECT `+supplierColumns+` FROM suppliers WHERE tenant_id=$1 AND id=$2`, tenantID, id))
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var poCount, grnCount, billCount, paymentCount int
	var purchaseValue, receivedQty, billed, paid, outstanding string
	var averageLeadDays *float64
	var lastPurchase *string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT
			(SELECT count(*) FROM purchase_orders WHERE tenant_id=$1 AND supplier_id=$2),
			(SELECT count(*) FROM goods_receipts WHERE tenant_id=$1 AND supplier_id=$2 AND status='posted'),
			(SELECT count(*) FROM supplier_bills WHERE tenant_id=$1 AND supplier_id=$2 AND status <> 'void'),
			(SELECT count(*) FROM supplier_payments WHERE tenant_id=$1 AND supplier_id=$2 AND status='posted'),
			COALESCE((SELECT sum(grand_total) FROM purchase_orders WHERE tenant_id=$1 AND supplier_id=$2 AND status <> 'cancelled'),0)::text,
			COALESCE((SELECT sum(grl.accepted_quantity) FROM goods_receipt_lines grl
			          JOIN goods_receipts gr ON gr.tenant_id=grl.tenant_id AND gr.id=grl.goods_receipt_id
			          WHERE grl.tenant_id=$1 AND gr.supplier_id=$2 AND gr.status='posted'),0)::text,
			COALESCE((SELECT sum(grand_total) FROM supplier_bills WHERE tenant_id=$1 AND supplier_id=$2 AND status <> 'void'),0)::text,
			COALESCE((SELECT sum(amount) FROM supplier_payments WHERE tenant_id=$1 AND supplier_id=$2 AND status='posted'),0)::text,
			COALESCE((SELECT sum(grand_total - amount_paid) FROM supplier_bills WHERE tenant_id=$1 AND supplier_id=$2 AND status <> 'void'),0)::text,
			(SELECT avg((gr.received_date - po.order_date))
			 FROM goods_receipts gr JOIN purchase_orders po ON po.tenant_id=gr.tenant_id AND po.id=gr.purchase_order_id
			 WHERE gr.tenant_id=$1 AND gr.supplier_id=$2 AND gr.status='posted'),
			(SELECT max(order_date)::text FROM purchase_orders WHERE tenant_id=$1 AND supplier_id=$2)`,
		tenantID, id).Scan(&poCount, &grnCount, &billCount, &paymentCount, &purchaseValue,
		&receivedQty, &billed, &paid, &outstanding, &averageLeadDays, &lastPurchase); err != nil {
		a.fail(w, r, err)
		return
	}
	type pricePoint struct {
		MaterialCode string `json:"material_code"`
		MaterialName string `json:"material_name"`
		UnitRate     string `json:"unit_rate"`
		OrderDate    string `json:"order_date"`
	}
	prices := []pricePoint{}
	rows, err := a.pool.Query(r.Context(), `
		SELECT m.code, m.name, pol.unit_rate::text, po.order_date::text
		FROM purchase_order_lines pol
		JOIN purchase_orders po ON po.tenant_id=pol.tenant_id AND po.id=pol.purchase_order_id
		JOIN materials m ON m.tenant_id=pol.tenant_id AND m.id=pol.material_id
		WHERE pol.tenant_id=$1 AND po.supplier_id=$2 AND po.status <> 'cancelled'
		ORDER BY po.order_date DESC LIMIT 50`, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var point pricePoint
		if err := rows.Scan(&point.MaterialCode, &point.MaterialName, &point.UnitRate, &point.OrderDate); err != nil {
			a.fail(w, r, err)
			return
		}
		prices = append(prices, point)
	}

	type recentOrder struct {
		ID         string `json:"id"`
		PONumber   string `json:"po_number"`
		OrderDate  string `json:"order_date"`
		Status     string `json:"status"`
		GrandTotal string `json:"grand_total"`
	}
	orders := []recentOrder{}
	orderRows, err := a.pool.Query(r.Context(), `
		SELECT id, po_number, order_date::text, status, grand_total::text
		FROM purchase_orders WHERE tenant_id=$1 AND supplier_id=$2
		ORDER BY order_date DESC, created_at DESC LIMIT 20`, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer orderRows.Close()
	for orderRows.Next() {
		var o recentOrder
		if err := orderRows.Scan(&o.ID, &o.PONumber, &o.OrderDate, &o.Status, &o.GrandTotal); err != nil {
			a.fail(w, r, err)
			return
		}
		orders = append(orders, o)
	}

	summary := map[string]any{
		"purchase_orders": poCount, "goods_receipts": grnCount, "bills": billCount,
		"payments": paymentCount, "purchase_value": moneyString(decimal.RequireFromString(purchaseValue)),
		"received_quantity": receivedQty, "billed": moneyString(decimal.RequireFromString(billed)),
		"paid":               moneyString(decimal.RequireFromString(paid)),
		"outstanding":        moneyString(decimal.RequireFromString(outstanding)),
		"last_purchase_date": lastPurchase,
	}
	if averageLeadDays != nil {
		summary["average_lead_days"] = decimal.NewFromFloat(*averageLeadDays).Round(1).String()
	} else {
		summary["average_lead_days"] = nil
	}
	writeData(w, http.StatusOK, map[string]any{
		"supplier": s, "summary": summary, "price_history": prices, "recent_orders": orders,
	}, nil)
}

func supplierNormalizedName(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}
