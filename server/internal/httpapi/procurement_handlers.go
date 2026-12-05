package httpapi

import (
	"context"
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
	"github.com/sewio/sewio/internal/metering"
	"github.com/sewio/sewio/internal/numbering"
)

// ---------------------------------------------------------------------------
// Suppliers
// ---------------------------------------------------------------------------

type supplier struct {
	ID               string  `json:"id"`
	Code             string  `json:"code"`
	Name             string  `json:"name"`
	Phone            *string `json:"phone,omitempty"`
	Email            *string `json:"email,omitempty"`
	GSTIN            *string `json:"gstin,omitempty"`
	PaymentTermsDays int     `json:"payment_terms_days"`
	DefaultCurrency  string  `json:"default_currency"`
	Notes            *string `json:"notes,omitempty"`
	Status           string  `json:"status"`
	Version          int     `json:"version"`
}

const supplierColumns = `
	id, code, name, phone, email, gstin, payment_terms_days, default_currency, notes, status, version`

func scanSupplier(row rowScanner) (supplier, error) {
	var s supplier
	err := row.Scan(&s.ID, &s.Code, &s.Name, &s.Phone, &s.Email, &s.GSTIN,
		&s.PaymentTermsDays, &s.DefaultCurrency, &s.Notes, &s.Status, &s.Version)
	return s, err
}

func (a *API) handleListSuppliers(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "suppliers.view") {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT `+supplierColumns+` FROM suppliers
		WHERE tenant_id=$1 AND ($2='' OR name ILIKE $2 ESCAPE '\' OR code ILIKE $2 ESCAPE '\')
		ORDER BY name LIMIT 200`, p.ActiveTenant.ID, likePattern(q))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []supplier{}
	for rows.Next() {
		s, err := scanSupplier(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, s)
	}
	writeData(w, http.StatusOK, out, nil)
}

type supplierRequest struct {
	Code             string          `json:"code"`
	Name             string          `json:"name"`
	Phone            string          `json:"phone"`
	Email            string          `json:"email"`
	GSTIN            string          `json:"gstin"`
	PaymentTermsDays int             `json:"payment_terms_days"`
	Notes            string          `json:"notes"`
	Address          json.RawMessage `json:"address"`
}

func (a *API) handleCreateSupplier(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "suppliers.create") {
		return
	}
	if err := a.checkUsageEntitlement(r.Context(), p.ActiveTenant.ID, metering.Records, 1); err != nil {
		a.fail(w, r, err)
		return
	}
	var req supplierRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 200 {
		a.fail(w, r, invalid("name", "REQUIRED", "Supplier name is required."))
		return
	}
	if req.GSTIN != "" && !gstinPattern.MatchString(strings.ToUpper(req.GSTIN)) {
		a.fail(w, r, invalid("gstin", "INVALID_FORMAT", "GSTIN must be a valid 15-character identifier."))
		return
	}
	address := req.Address
	if len(address) == 0 {
		address = []byte("{}")
	}
	duplicateWarnings, err := a.supplierDuplicateWarnings(r, p.ActiveTenant.ID, req.Name, req.Phone, strings.ToUpper(req.GSTIN))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		code := req.Code
		if code == "" {
			generated, err := numbering.Next(r.Context(), tx, p.ActiveTenant.ID, "supplier", "SUP-", 5)
			if err != nil {
				return err
			}
			code = generated
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO suppliers
				(tenant_id, code, name, phone, email, gstin, address_json, payment_terms_days, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
			p.ActiveTenant.ID, code, req.Name, nullIfEmpty(req.Phone), nullIfEmpty(strings.ToLower(req.Email)),
			nullIfEmpty(strings.ToUpper(req.GSTIN)), address, req.PaymentTermsDays, nullIfEmpty(req.Notes), p.User.ID).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
			Action: "supplier.created", EntityType: "supplier", EntityID: &id, After: req,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A supplier with this code already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	s, err := scanSupplier(a.pool.QueryRow(r.Context(), `
		SELECT `+supplierColumns+` FROM suppliers WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, s, map[string]any{"warnings": duplicateWarnings})
}

func (a *API) handleGetSupplier(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "suppliers.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	s, err := scanSupplier(a.pool.QueryRow(r.Context(), `
		SELECT `+supplierColumns+` FROM suppliers WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id))
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, s, nil)
}

func (a *API) handleUpdateSupplier(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "suppliers.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req supplierRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		a.fail(w, r, invalid("name", "REQUIRED", "Supplier name is required."))
		return
	}
	var s supplier
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		s, err = scanSupplier(tx.QueryRow(r.Context(), `
			UPDATE suppliers SET name=$3, phone=$4, email=$5, gstin=$6, payment_terms_days=$7,
			 notes=$8, version=version+1
			WHERE tenant_id=$1 AND id=$2 RETURNING `+supplierColumns,
			p.ActiveTenant.ID, id, req.Name, nullIfEmpty(req.Phone),
			nullIfEmpty(strings.ToLower(req.Email)), nullIfEmpty(strings.ToUpper(req.GSTIN)),
			req.PaymentTermsDays, nullIfEmpty(req.Notes)))
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
			Action: "supplier.updated", EntityType: "supplier", EntityID: &id, After: req,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, s, nil)
}

// ---------------------------------------------------------------------------
// Purchase orders
// ---------------------------------------------------------------------------

type purchaseOrderLine struct {
	ID               string `json:"id"`
	MaterialID       string `json:"material_id"`
	MaterialName     string `json:"material_name"`
	Description      string `json:"description"`
	Quantity         string `json:"quantity"`
	ReceivedQuantity string `json:"received_quantity"`
	Unit             string `json:"unit"`
	UnitRate         string `json:"unit_rate"`
	TaxRate          string `json:"tax_rate"`
	LineSubtotal     string `json:"line_subtotal"`
	TaxAmount        string `json:"tax_amount"`
	LineTotal        string `json:"line_total"`
}

type purchaseOrder struct {
	ID           string              `json:"id"`
	PONumber     string              `json:"po_number"`
	SupplierID   string              `json:"supplier_id"`
	SupplierName string              `json:"supplier_name"`
	OrderDate    string              `json:"order_date"`
	ExpectedDate string              `json:"expected_date"`
	Status       string              `json:"status"`
	Currency     string              `json:"currency"`
	Subtotal     string              `json:"subtotal"`
	TaxTotal     string              `json:"tax_total"`
	GrandTotal   string              `json:"grand_total"`
	Notes        *string             `json:"notes,omitempty"`
	Version      int                 `json:"version"`
	CreatedAt    time.Time           `json:"created_at"`
	Lines        []purchaseOrderLine `json:"lines,omitempty"`
}

const purchaseOrderSelect = `
	SELECT po.id, po.po_number, po.supplier_id, s.name, po.order_date::text, po.expected_date::text,
	       po.status, po.currency, po.subtotal::text, po.tax_total::text, po.grand_total::text,
	       po.notes, po.version, po.created_at
	FROM purchase_orders po
	JOIN suppliers s ON s.tenant_id=po.tenant_id AND s.id=po.supplier_id`

func scanPurchaseOrder(row rowScanner) (purchaseOrder, error) {
	var po purchaseOrder
	err := row.Scan(&po.ID, &po.PONumber, &po.SupplierID, &po.SupplierName, &po.OrderDate,
		&po.ExpectedDate, &po.Status, &po.Currency, &po.Subtotal, &po.TaxTotal,
		&po.GrandTotal, &po.Notes, &po.Version, &po.CreatedAt)
	return po, err
}

func (a *API) loadPurchaseOrderLines(ctx context.Context, tenantID, poID string) ([]purchaseOrderLine, error) {
	rows, err := a.pool.Query(ctx, `
		SELECT l.id, l.material_id, m.name, l.description, l.quantity::text, l.received_quantity::text,
		       COALESCE(u.code,''), l.unit_rate::text, l.tax_rate::text, l.line_subtotal::text,
		       l.tax_amount::text, l.line_total::text
		FROM purchase_order_lines l
		JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		LEFT JOIN units_of_measure u ON u.tenant_id=m.tenant_id AND u.id=l.unit_id
		WHERE l.tenant_id=$1 AND l.purchase_order_id=$2 ORDER BY l.sort_order`, tenantID, poID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []purchaseOrderLine
	for rows.Next() {
		var l purchaseOrderLine
		if err := rows.Scan(&l.ID, &l.MaterialID, &l.MaterialName, &l.Description, &l.Quantity,
			&l.ReceivedQuantity, &l.Unit, &l.UnitRate, &l.TaxRate, &l.LineSubtotal,
			&l.TaxAmount, &l.LineTotal); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (a *API) loadPurchaseOrder(ctx context.Context, tenantID, id string) (purchaseOrder, error) {
	po, err := scanPurchaseOrder(a.pool.QueryRow(ctx, purchaseOrderSelect+`
		WHERE po.tenant_id=$1 AND po.id=$2`, tenantID, id))
	if err != nil {
		return purchaseOrder{}, err
	}
	po.Lines, err = a.loadPurchaseOrderLines(ctx, tenantID, id)
	return po, err
}

type poLineInput struct {
	MaterialID  string `json:"material_id"`
	Description string `json:"description"`
	Quantity    string `json:"quantity"`
	UnitID      string `json:"unit_id"`
	UnitRate    string `json:"unit_rate"`
	TaxRate     string `json:"tax_rate"`
}

type poCreateRequest struct {
	SupplierID   string        `json:"supplier_id"`
	OrderDate    string        `json:"order_date"`
	ExpectedDate string        `json:"expected_date"`
	Notes        string        `json:"notes"`
	Terms        string        `json:"terms"`
	Lines        []poLineInput `json:"lines"`
}

func (a *API) handleCreatePurchaseOrder(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.create") {
		return
	}
	var req poCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.SupplierID); err != nil {
		a.fail(w, r, invalid("supplier_id", "INVALID", "Select a valid supplier."))
		return
	}
	orderDate, err := parseDate(req.OrderDate, "order_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	expected, err := parseDate(req.ExpectedDate, "expected_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if expected.Before(orderDate) {
		a.fail(w, r, invalid("expected_date", "DATE_ORDER", "Expected date must not precede the order date."))
		return
	}
	if len(req.Lines) == 0 || len(req.Lines) > 100 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "A purchase order needs between 1 and 100 lines."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var supplierName string
	if err := a.pool.QueryRow(r.Context(), `SELECT name FROM suppliers WHERE tenant_id=$1 AND id=$2 AND status='active'`,
		tenantID, req.SupplierID).Scan(&supplierName); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, invalid("supplier_id", "NOT_FOUND", "Supplier was not found."))
			return
		}
		a.fail(w, r, err)
		return
	}

	type computed struct {
		in       poLineInput
		qty      decimal.Decimal
		rate     decimal.Decimal
		taxRate  decimal.Decimal
		subtotal decimal.Decimal
		tax      decimal.Decimal
		total    decimal.Decimal
	}
	var lines []computed
	subtotal := decimal.Zero
	taxTotal := decimal.Zero
	for _, in := range req.Lines {
		if _, err := uuid.Parse(in.MaterialID); err != nil {
			a.fail(w, r, invalid("material_id", "INVALID", "Select a valid material."))
			return
		}
		in.Description = strings.TrimSpace(in.Description)
		if in.Description == "" {
			a.fail(w, r, invalid("description", "REQUIRED", "Line description is required."))
			return
		}
		var materialExists bool
		if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM materials WHERE tenant_id=$1 AND id=$2)`,
			tenantID, in.MaterialID).Scan(&materialExists); err != nil {
			a.fail(w, r, err)
			return
		}
		if !materialExists {
			a.fail(w, r, invalid("material_id", "NOT_FOUND", "Material was not found."))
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
		}
		lineSubtotal := qty.Mul(rate)
		tax := lineSubtotal.Mul(taxRate).Div(decimal.NewFromInt(100))
		total := lineSubtotal.Add(tax)
		subtotal = subtotal.Add(lineSubtotal)
		taxTotal = taxTotal.Add(tax)
		lines = append(lines, computed{in, qty, rate, taxRate, lineSubtotal, tax, total})
	}
	grandTotal := subtotal.Add(taxTotal)

	var poID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "purchase_order", "PO-", 5)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO purchase_orders
				(tenant_id, po_number, supplier_id, order_date, expected_date, status, currency,
				 subtotal, tax_total, grand_total, terms, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,'draft',$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
			tenantID, number, req.SupplierID, orderDate, expected, p.ActiveTenant.Currency,
			subtotal.StringFixed(4), taxTotal.StringFixed(4), grandTotal.StringFixed(4),
			nullIfEmpty(req.Terms), nullIfEmpty(req.Notes), p.User.ID).Scan(&poID); err != nil {
			return err
		}
		for i, l := range lines {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO purchase_order_lines
					(tenant_id, purchase_order_id, material_id, description, quantity, unit_id,
					 unit_rate, tax_rate, line_subtotal, tax_amount, line_total, sort_order)
				VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8,$9,$10,$11,$12)`,
				tenantID, poID, l.in.MaterialID, l.in.Description, l.qty.String(), l.in.UnitID,
				l.rate.String(), l.taxRate.String(), l.subtotal.StringFixed(4), l.tax.StringFixed(4),
				l.total.StringFixed(4), i); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "purchase_order.created", EntityType: "purchase_order", EntityID: &poID,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	po, err := a.loadPurchaseOrder(r.Context(), tenantID, poID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, po, nil)
}

func (a *API) handleListPurchaseOrders(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	supplierID := strings.TrimSpace(r.URL.Query().Get("supplier_id"))
	rows, err := a.pool.Query(r.Context(), purchaseOrderSelect+`
		WHERE po.tenant_id=$1 AND ($2='' OR po.status=$2)
		  AND (NULLIF($3,'')::uuid IS NULL OR po.supplier_id=NULLIF($3,'')::uuid)
		ORDER BY po.created_at DESC LIMIT 100`, p.ActiveTenant.ID, status, supplierID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []purchaseOrder{}
	for rows.Next() {
		po, err := scanPurchaseOrder(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, po)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleGetPurchaseOrder(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	po, err := a.loadPurchaseOrder(r.Context(), p.ActiveTenant.ID, id)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, po, nil)
}

func (a *API) handlePurchaseOrderAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	action := r.PathValue("action")
	permission := "procurement.edit"
	if action == "approve" {
		permission = "procurement.approve"
	}
	if !requirePermission(w, r, p, permission) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var current, grandTotalRaw string
	if err := a.pool.QueryRow(r.Context(), `SELECT status, grand_total::text FROM purchase_orders WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id).Scan(&current, &grandTotalRaw); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, errNotFound)
			return
		}
		a.fail(w, r, err)
		return
	}
	next := ""
	switch action {
	case "submit":
		if current == "draft" {
			next = "pending_approval"
		}
	case "approve":
		if current == "pending_approval" || current == "draft" {
			next = "approved"
		}
	case "send":
		if current == "approved" {
			next = "sent"
		}
	case "cancel":
		if current == "draft" || current == "pending_approval" || current == "approved" || current == "sent" {
			next = "cancelled"
		}
	}
	if next == "" {
		a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Purchase order cannot move to "+action+" from "+current+"."))
		return
	}
	if action == "approve" && current == "pending_approval" {
		var steps int
		_ = a.pool.QueryRow(r.Context(), `
			SELECT count(*) FROM purchase_order_approvals
			WHERE tenant_id=$1 AND purchase_order_id=$2`, p.ActiveTenant.ID, id).Scan(&steps)
		if steps > 0 {
			a.handlePurchaseApprovalStep(w, r, p, current)
			return
		}
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		set := "status=$3, version=version+1"
		args := []any{tenantID, id, next}
		if next == "approved" {
			set += ", approved_by=$4, approved_at=now()"
			args = append(args, p.User.ID)
		}
		if _, err := tx.Exec(r.Context(), `UPDATE purchase_orders SET `+set+` WHERE tenant_id=$1 AND id=$2`, args...); err != nil {
			return err
		}
		if next == "pending_approval" {
			if err := a.createPurchaseApprovalSteps(r.Context(), tx, tenantID, id,
				decimal.RequireFromString(grandTotalRaw)); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "purchase_order." + next, EntityType: "purchase_order", EntityID: &id,
			Before: map[string]any{"status": current}, After: map[string]any{"status": next},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	po, err := a.loadPurchaseOrder(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, po, nil)
}

// ---------------------------------------------------------------------------
// Goods receipts
// ---------------------------------------------------------------------------

type grnLine struct {
	ID                  string `json:"id"`
	PurchaseOrderLineID string `json:"purchase_order_line_id"`
	MaterialID          string `json:"material_id"`
	MaterialName        string `json:"material_name"`
	ReceivedQuantity    string `json:"received_quantity"`
	AcceptedQuantity    string `json:"accepted_quantity"`
	RejectedQuantity    string `json:"rejected_quantity"`
	UnitCost            string `json:"unit_cost"`
}

type goodsReceipt struct {
	ID                 string    `json:"id"`
	GRNNumber          string    `json:"grn_number"`
	PurchaseOrderID    string    `json:"purchase_order_id"`
	PONumber           string    `json:"po_number"`
	SupplierName       string    `json:"supplier_name"`
	ReceivedDate       string    `json:"received_date"`
	Status             string    `json:"status"`
	SupplierInvoiceRef *string   `json:"supplier_invoice_ref,omitempty"`
	ChallanRef         *string   `json:"challan_ref,omitempty"`
	Notes              *string   `json:"notes,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	Lines              []grnLine `json:"lines,omitempty"`
}

const grnSelect = `
	SELECT g.id, g.grn_number, g.purchase_order_id, po.po_number, s.name, g.received_date::text,
	       g.status, g.supplier_invoice_ref, g.challan_ref, g.notes, g.created_at
	FROM goods_receipts g
	JOIN purchase_orders po ON po.tenant_id=g.tenant_id AND po.id=g.purchase_order_id
	JOIN suppliers s ON s.tenant_id=g.tenant_id AND s.id=g.supplier_id`

func scanGRN(row rowScanner) (goodsReceipt, error) {
	var g goodsReceipt
	err := row.Scan(&g.ID, &g.GRNNumber, &g.PurchaseOrderID, &g.PONumber, &g.SupplierName,
		&g.ReceivedDate, &g.Status, &g.SupplierInvoiceRef, &g.ChallanRef, &g.Notes, &g.CreatedAt)
	return g, err
}

func (a *API) loadGRNLines(ctx context.Context, tenantID, id string) ([]grnLine, error) {
	rows, err := a.pool.Query(ctx, `
		SELECT l.id, l.purchase_order_line_id, l.material_id, m.name, l.received_quantity::text,
		       l.accepted_quantity::text, l.rejected_quantity::text, l.unit_cost::text
		FROM goods_receipt_lines l
		JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		WHERE l.tenant_id=$1 AND l.goods_receipt_id=$2`, tenantID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []grnLine
	for rows.Next() {
		var l grnLine
		if err := rows.Scan(&l.ID, &l.PurchaseOrderLineID, &l.MaterialID, &l.MaterialName,
			&l.ReceivedQuantity, &l.AcceptedQuantity, &l.RejectedQuantity, &l.UnitCost); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (a *API) loadGRN(ctx context.Context, tenantID, id string) (goodsReceipt, error) {
	g, err := scanGRN(a.pool.QueryRow(ctx, grnSelect+` WHERE g.tenant_id=$1 AND g.id=$2`, tenantID, id))
	if err != nil {
		return goodsReceipt{}, err
	}
	g.Lines, err = a.loadGRNLines(ctx, tenantID, id)
	return g, err
}

type grnLineInput struct {
	PurchaseOrderLineID string `json:"purchase_order_line_id"`
	ReceivedQuantity    string `json:"received_quantity"`
	AcceptedQuantity    string `json:"accepted_quantity"`
	RejectedQuantity    string `json:"rejected_quantity"`
	LocationID          string `json:"location_id"`
	LotNumber           string `json:"lot_number"`
	UnitCost            string `json:"unit_cost"`
}

type grnCreateRequest struct {
	PurchaseOrderID    string         `json:"purchase_order_id"`
	ReceivedDate       string         `json:"received_date"`
	SupplierInvoiceRef string         `json:"supplier_invoice_ref"`
	ChallanRef         string         `json:"challan_ref"`
	Notes              string         `json:"notes"`
	Lines              []grnLineInput `json:"lines"`
}

func (a *API) handleCreateGRN(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.post") {
		return
	}
	var req grnCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.PurchaseOrderID); err != nil {
		a.fail(w, r, invalid("purchase_order_id", "INVALID", "Select a valid purchase order."))
		return
	}
	date, err := parseDate(req.ReceivedDate, "received_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Lines) == 0 || len(req.Lines) > 100 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "A goods receipt needs between 1 and 100 lines."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var supplierID, poStatus string
	if err := a.pool.QueryRow(r.Context(), `SELECT supplier_id, status FROM purchase_orders WHERE tenant_id=$1 AND id=$2`,
		tenantID, req.PurchaseOrderID).Scan(&supplierID, &poStatus); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, invalid("purchase_order_id", "NOT_FOUND", "Purchase order was not found."))
			return
		}
		a.fail(w, r, err)
		return
	}
	if poStatus == "cancelled" || poStatus == "closed" {
		a.fail(w, r, invalid("purchase_order_id", "INVALID_STATE", "Receipts cannot be added to this purchase order."))
		return
	}

	type preparedLine struct {
		in                                     grnLineInput
		materialID                             string
		received, accepted, rejected, unitCost decimal.Decimal
		lotID                                  string
	}
	var prepared []preparedLine
	for _, in := range req.Lines {
		if _, err := uuid.Parse(in.PurchaseOrderLineID); err != nil {
			a.fail(w, r, invalid("lines", "INVALID", "Each line needs a valid purchase order line."))
			return
		}
		received, err := parseDecimal(in.ReceivedQuantity, "received_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		accepted, err := parseDecimal(in.AcceptedQuantity, "accepted_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		rejected := decimal.Zero
		if strings.TrimSpace(in.RejectedQuantity) != "" {
			rejected, err = parseDecimal(in.RejectedQuantity, "rejected_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
			if err != nil {
				a.fail(w, r, err)
				return
			}
		}
		if accepted.Add(rejected).GreaterThan(received) {
			a.fail(w, r, invalid("lines", "INVALID", "Accepted plus rejected quantity cannot exceed received quantity."))
			return
		}
		if in.LocationID == "" {
			a.fail(w, r, invalid("location_id", "REQUIRED", "Each receipt line needs a destination warehouse."))
			return
		}
		unitCost := decimal.Zero
		if strings.TrimSpace(in.UnitCost) != "" {
			unitCost, err = parseDecimal(in.UnitCost, "unit_cost", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
			if err != nil {
				a.fail(w, r, err)
				return
			}
		}
		prepared = append(prepared, preparedLine{in: in, received: received, accepted: accepted, rejected: rejected, unitCost: unitCost})
	}

	var grnID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		for i := range prepared {
			var materialID string
			var remaining decimal.Decimal
			if err := tx.QueryRow(r.Context(), `
				SELECT material_id, quantity - received_quantity FROM purchase_order_lines
				WHERE tenant_id=$1 AND purchase_order_id=$2 AND id=$3`,
				tenantID, req.PurchaseOrderID, prepared[i].in.PurchaseOrderLineID).
				Scan(&materialID, &remaining); err != nil {
				return invalid("lines", "NOT_FOUND", "A purchase order line was not found.")
			}
			if prepared[i].received.GreaterThan(remaining) {
				return invalid("lines", "OVER_RECEIPT", "Received quantity exceeds the remaining purchase order quantity.")
			}
			if err := validateWarehouse(r.Context(), tx, tenantID, prepared[i].in.LocationID); err != nil {
				return err
			}
			lotID, err := resolveLot(r.Context(), tx, tenantID, materialID, prepared[i].in.LotNumber)
			if err != nil {
				return err
			}
			prepared[i].materialID = materialID
			prepared[i].lotID = lotID
		}

		number, err := numbering.Next(r.Context(), tx, tenantID, "goods_receipt", "GRN-", 5)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO goods_receipts
				(tenant_id, grn_number, purchase_order_id, supplier_id, received_date, status,
				 supplier_invoice_ref, challan_ref, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,'draft',$6,$7,$8,$9) RETURNING id`,
			tenantID, number, req.PurchaseOrderID, supplierID, date, nullIfEmpty(req.SupplierInvoiceRef),
			nullIfEmpty(req.ChallanRef), nullIfEmpty(req.Notes), p.User.ID).Scan(&grnID); err != nil {
			return err
		}
		for _, l := range prepared {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO goods_receipt_lines
					(tenant_id, goods_receipt_id, purchase_order_line_id, material_id, lot_id, location_id,
					 received_quantity, accepted_quantity, rejected_quantity, unit_cost)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
				tenantID, grnID, l.in.PurchaseOrderLineID, l.materialID, l.lotID, l.in.LocationID,
				l.received.String(), l.accepted.String(), l.rejected.String(), l.unitCost.StringFixed(4)); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "goods_receipt.created", EntityType: "goods_receipt", EntityID: &grnID,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	g, err := a.loadGRN(r.Context(), tenantID, grnID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, g, nil)
}

func (a *API) handleListGRNs(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	poID := strings.TrimSpace(r.URL.Query().Get("purchase_order_id"))
	rows, err := a.pool.Query(r.Context(), grnSelect+`
		WHERE g.tenant_id=$1 AND (NULLIF($2,'')::uuid IS NULL OR g.purchase_order_id=NULLIF($2,'')::uuid)
		ORDER BY g.created_at DESC LIMIT 100`, p.ActiveTenant.ID, poID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []goodsReceipt{}
	for rows.Next() {
		g, err := scanGRN(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, g)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleGetGRN(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	g, err := a.loadGRN(r.Context(), p.ActiveTenant.ID, id)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, g, nil)
}

func (a *API) handleGRNAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.post") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	action := r.PathValue("action")
	tenantID := p.ActiveTenant.ID
	var current, poID, date string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status, purchase_order_id, received_date::text FROM goods_receipts
		WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&current, &poID, &date); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, errNotFound)
			return
		}
		a.fail(w, r, err)
		return
	}
	next := ""
	switch action {
	case "inspect":
		if current == "draft" {
			next = "inspected"
		}
	case "post":
		if current == "inspected" || current == "draft" {
			next = "posted"
		}
	case "cancel":
		if current == "draft" || current == "inspected" {
			next = "cancelled"
		}
	default:
		a.fail(w, r, errNotFound)
		return
	}
	if next == "" {
		a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Goods receipt cannot move to "+action+" from "+current+"."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if next == "posted" {
			var txnID, txnNumber string
			number, err := numbering.Next(r.Context(), tx, tenantID, "inventory_txn", "TXN-", 6)
			if err != nil {
				return err
			}
			txnNumber = number
			if err := tx.QueryRow(r.Context(), `
				INSERT INTO inventory_transactions
					(tenant_id, transaction_number, transaction_type, transaction_date, source_document_type,
					 source_document_id, notes, posted_at, posted_by)
				VALUES ($1,$2,'receipt',$3,'goods_receipt',$4,'Goods receipt',$5,$6) RETURNING id`,
				tenantID, txnNumber, date, id, time.Now(), p.User.ID).Scan(&txnID); err != nil {
				return err
			}
			rows, err := tx.Query(r.Context(), `
				SELECT purchase_order_line_id, material_id, lot_id, location_id, received_quantity,
				       accepted_quantity, unit_cost
				FROM goods_receipt_lines WHERE tenant_id=$1 AND goods_receipt_id=$2`, tenantID, id)
			if err != nil {
				return err
			}
			type gl struct {
				poLine, material, lot, location string
				received, accepted, cost        decimal.Decimal
			}
			var list []gl
			for rows.Next() {
				var l gl
				if err := rows.Scan(&l.poLine, &l.material, &l.lot, &l.location, &l.received, &l.accepted, &l.cost); err != nil {
					rows.Close()
					return err
				}
				list = append(list, l)
			}
			rows.Close()
			for _, l := range list {
				if l.accepted.IsZero() {
					continue
				}
				onHand, reserved, err := lockBalance(r.Context(), tx, tenantID, l.material, l.location, l.lot)
				if err != nil {
					return err
				}
				if err := setBalance(r.Context(), tx, tenantID, l.material, l.location, l.lot, onHand.Add(l.accepted), reserved); err != nil {
					return err
				}
				value := l.cost.Mul(l.accepted)
				if _, err := tx.Exec(r.Context(), `
					INSERT INTO inventory_transaction_lines
						(tenant_id, transaction_id, material_id, lot_id, to_location_id, quantity,
						 base_quantity, unit_cost, value, line_type)
					VALUES ($1,$2,$3,$4,$5,$6,$6,$7,$8,'receipt')`,
					tenantID, txnID, l.material, l.lot, l.location, l.accepted.String(),
					l.cost.StringFixed(4), value.StringFixed(4)); err != nil {
					return err
				}
				if _, err := tx.Exec(r.Context(), `
					UPDATE purchase_order_lines
					SET received_quantity = received_quantity + $4
					WHERE tenant_id=$1 AND purchase_order_id=$2 AND id=$3`,
					tenantID, poID, l.poLine, l.received.String()); err != nil {
					return err
				}
			}
			var outstanding int
			if err := tx.QueryRow(r.Context(), `
				SELECT count(*) FROM purchase_order_lines
				WHERE tenant_id=$1 AND purchase_order_id=$2 AND received_quantity < quantity`,
				tenantID, poID).Scan(&outstanding); err != nil {
				return err
			}
			poStatus := "received"
			if outstanding > 0 {
				poStatus = "partially_received"
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE purchase_orders SET status=$3, version=version+1 WHERE tenant_id=$1 AND id=$2`,
				tenantID, poID, poStatus); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
				VALUES ($1,'goods_receipt.posted','goods_receipt',$2,$3)`,
				tenantID, id, map[string]any{"goods_receipt_id": id, "purchase_order_id": poID}); err != nil {
				return err
			}
		}
		set := "status=$3, updated_at=now()"
		args := []any{tenantID, id, next}
		if next == "posted" {
			set += ", posted_at=now(), posted_by=$4"
			args = append(args, p.User.ID)
		}
		if _, err := tx.Exec(r.Context(), `UPDATE goods_receipts SET `+set+` WHERE tenant_id=$1 AND id=$2`, args...); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "goods_receipt." + next, EntityType: "goods_receipt", EntityID: &id,
			Before: map[string]any{"status": current}, After: map[string]any{"status": next},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	g, err := a.loadGRN(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, g, nil)
}
