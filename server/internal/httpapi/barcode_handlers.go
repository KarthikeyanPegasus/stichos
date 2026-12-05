package httpapi

import (
	"bytes"
	"fmt"
	"image/png"
	"net/http"
	"strings"
	"time"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/code128"
	"github.com/go-pdf/fpdf"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

type barcodeHit struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Label string `json:"label"`
	Code  string `json:"code"`
	Extra string `json:"extra,omitempty"`
}

func (a *API) handleBarcodeLookup(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	hits := []barcodeHit{}
	appendHits := func(query string) {
		rows, err := a.pool.Query(r.Context(), query, tenantID, code, code)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var hit barcodeHit
			if err := rows.Scan(&hit.Type, &hit.ID, &hit.Label, &hit.Code, &hit.Extra); err == nil {
				hits = append(hits, hit)
			}
		}
	}
	appendHits(`SELECT 'material', id::text, name, code, '' FROM materials
		WHERE tenant_id=$1 AND (upper(code)=upper($2) OR upper(COALESCE(barcode,''))=upper($3)) LIMIT 5`)
	appendHits(`SELECT 'product', id::text, name, sku, '' FROM products
		WHERE tenant_id=$1 AND (upper(sku)=upper($2) OR upper(COALESCE(barcode,''))=upper($3)) LIMIT 5`)
	appendHits(`SELECT 'invoice', id::text, invoice_number, invoice_number, '' FROM sales_invoices
		WHERE tenant_id=$1 AND (upper(invoice_number)=upper($2) OR upper(invoice_number)=upper($3)) LIMIT 5`)
	appendHits(`SELECT 'order', id::text, order_number, order_number, '' FROM sales_orders
		WHERE tenant_id=$1 AND (upper(order_number)=upper($2) OR upper(order_number)=upper($3)) LIMIT 5`)
	appendHits(`SELECT 'work_order', id::text, work_order_number, work_order_number, '' FROM work_orders
		WHERE tenant_id=$1 AND (upper(work_order_number)=upper($2) OR upper(work_order_number)=upper($3)) LIMIT 5`)
	appendHits(`SELECT 'delivery', id::text, delivery_number, delivery_number, '' FROM deliveries
		WHERE tenant_id=$1 AND (upper(delivery_number)=upper($2) OR upper(delivery_number)=upper($3)) LIMIT 5`)
	appendHits(`SELECT 'worker', id::text, name, worker_code, '' FROM workers
		WHERE tenant_id=$1 AND (upper(worker_code)=upper($2) OR upper(worker_code)=upper($3)) LIMIT 5`)
	if len(hits) == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, hits, nil)
}

func makeBarcodeImage(value string) ([]byte, error) {
	img, err := code128.Encode(value)
	if err != nil {
		return nil, err
	}
	scaled, err := barcode.Scale(img, 260, 60)
	if err != nil {
		return nil, err
	}
	buf := &bytes.Buffer{}
	if err := png.Encode(buf, scaled); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (a *API) handleBarcodeLabelsPDF(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	docType := strings.TrimSpace(r.URL.Query().Get("type"))
	if docType != "material" && docType != "product" {
		a.fail(w, r, invalid("type", "INVALID", "Type must be material or product."))
		return
	}
	permission := "inventory.view"
	if docType == "product" {
		permission = "products.view"
	}
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, permission) {
		return
	}
	ids := strings.Split(r.URL.Query().Get("ids"), ",")
	if len(ids) == 0 || len(ids) > 60 {
		a.fail(w, r, invalid("ids", "OUT_OF_RANGE", "Select between 1 and 60 items."))
		return
	}
	type label struct{ name, code string }
	labels := []label{}
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if _, err := uuid.Parse(id); err != nil {
			continue
		}
		var name, code string
		query := `SELECT name, code FROM materials WHERE tenant_id=$1 AND id=$2`
		if docType == "product" {
			query = `SELECT name, sku FROM products WHERE tenant_id=$1 AND id=$2`
		}
		if err := a.pool.QueryRow(r.Context(), query, p.ActiveTenant.ID, id).Scan(&name, &code); err == nil {
			labels = append(labels, label{name: name, code: code})
		}
	}
	if len(labels) == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	pdf := newDocumentPDF()
	pdf.SetFont("Helvetica", "B", 14)
	pdf.CellFormat(0, 8, "Barcode labels", "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 8)
	pdf.SetTextColor(100, 100, 100)
	pdf.CellFormat(0, 5, fmt.Sprintf("%d label(s) · %s", len(labels), time.Now().Format("02 Jan 2006")), "", 1, "L", false, 0, "")
	pdf.SetTextColor(20, 20, 20)
	pdf.Ln(3)
	startY := pdf.GetY()
	for i, item := range labels {
		col := i % 2
		row := i / 2
		x := 15.0 + float64(col)*90
		y := startY + float64(row)*38
		if y > 250 {
			pdf.AddPage()
			startY = 15
			y = startY
			row = 0
		}
		pdf.Rect(x, y, 85, 34, "D")
		pdf.SetXY(x+3, y+2)
		pdf.SetFont("Helvetica", "B", 8)
		name := item.name
		if len(name) > 38 {
			name = name[:38] + "…"
		}
		pdf.CellFormat(79, 4, name, "", 1, "L", false, 0, "")
		pdf.SetXY(x+3, y+7)
		pdf.SetFont("Helvetica", "", 7)
		pdf.CellFormat(79, 4, item.code, "", 1, "L", false, 0, "")
		if png, err := makeBarcodeImage(item.code); err == nil {
			imageName := fmt.Sprintf("bc-%d", i)
			options := fpdf.ImageOptions{ImageType: "PNG"}
			if img := pdf.RegisterImageOptionsReader(imageName, options, bytes.NewReader(png)); img != nil {
				pdf.ImageOptions(imageName, x+8, y+13, 68, 16, false, options, 0, "")
			}
		}
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="barcode-labels.pdf"`)
	if err := pdf.Output(w); err != nil {
		a.fail(w, r, err)
	}
}

func (a *API) handleScanIssue(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.post") {
		return
	}
	var req struct {
		Barcode    string `json:"barcode"`
		Quantity   string `json:"quantity"`
		LocationID string `json:"location_id"`
		Notes      string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Barcode = strings.TrimSpace(req.Barcode)
	if req.Barcode == "" || req.LocationID == "" {
		a.fail(w, r, invalid("barcode", "REQUIRED", "Scan a material barcode and choose a location."))
		return
	}
	if _, err := uuid.Parse(req.LocationID); err != nil {
		a.fail(w, r, invalid("location_id", "INVALID", "Select a warehouse."))
		return
	}
	qty, err := parseDecimal(req.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var materialID, materialName, unitID string
	err = a.pool.QueryRow(r.Context(), `
		SELECT id::text, name, COALESCE(base_unit_id::text,'') FROM materials
		WHERE tenant_id=$1 AND (upper(code)=upper($2) OR upper(COALESCE(barcode,''))=upper($2))`,
		tenantID, req.Barcode).Scan(&materialID, &materialName, &unitID)
	if err != nil {
		a.fail(w, r, invalid("barcode", "NOT_FOUND", "No material matches this barcode."))
		return
	}
	zeroLot := "00000000-0000-0000-0000-000000000000"
	var txnID, txnNumber string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := validateWarehouse(r.Context(), tx, tenantID, req.LocationID); err != nil {
			return err
		}
		onHand, reserved, err := lockBalance(r.Context(), tx, tenantID, materialID, req.LocationID, zeroLot)
		if err != nil {
			return err
		}
		if onHand.Sub(qty).LessThan(reserved) {
			return invalid("quantity", "INSUFFICIENT_STOCK", "Issue quantity exceeds available stock.")
		}
		if err := setBalance(r.Context(), tx, tenantID, materialID, req.LocationID, zeroLot, onHand.Sub(qty), reserved); err != nil {
			return err
		}
		number, err := numbering.Next(r.Context(), tx, tenantID, "inventory_txn", "TXN-", 6)
		if err != nil {
			return err
		}
		txnNumber = number
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO inventory_transactions
				(tenant_id, transaction_number, transaction_type, transaction_date,
				 source_document_type, notes, posted_at, posted_by)
			VALUES ($1,$2,'issue',CURRENT_DATE,'barcode_scan',$3,now(),$4) RETURNING id`,
			tenantID, number, nullIfEmpty(req.Notes), p.User.ID).Scan(&txnID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO inventory_transaction_lines
				(tenant_id, transaction_id, material_id, lot_id, from_location_id, quantity, unit_id,
				 base_quantity, line_type, notes)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,'')::uuid,$8,'issue',$9)`,
			tenantID, txnID, materialID, zeroLot, req.LocationID, qty.String(), unitID,
			qty.String(), nullIfEmpty(req.Notes)); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "inventory.scan_issue", EntityType: "inventory_transaction", EntityID: &txnID,
			After: map[string]any{"barcode": req.Barcode, "material_id": materialID,
				"quantity": qty.String(), "location_id": req.LocationID},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{
		"transaction_id": txnID, "transaction_number": txnNumber, "material_id": materialID,
		"material_name": materialName, "quantity": qty.String(),
	}, nil)
}
