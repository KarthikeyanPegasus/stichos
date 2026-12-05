package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

func (a *API) importGenericHandler(importType string) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, principal identity.Principal) {
		a.handleGenericImport(w, r, principal, importType)
	}
}

func (a *API) handleGenericImport(w http.ResponseWriter, r *http.Request, principal identity.Principal, importType string) {
	if !requireTenant(w, r, principal) || !requirePermission(w, r, principal, "data.import") {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		a.fail(w, r, invalid("file", "TOO_LARGE", "Upload a CSV or XLSX file up to 10 MB."))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		a.fail(w, r, invalid("file", "REQUIRED", "Select a file."))
		return
	}
	defer file.Close()
	records, err := readImportRows(file, header.Filename)
	if err != nil || len(records) < 2 {
		a.fail(w, r, invalid("file", "INVALID_FILE", "Upload a CSV or XLSX file with a header and data rows."))
		return
	}
	headers := map[string]int{}
	for i, h := range records[0] {
		headers[strings.ToLower(strings.TrimSpace(h))] = i
	}
	mapping, err := parseImportMapping(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	type rowData struct {
		rowNumber  int
		source     map[string]string
		normalized map[string]any
		status     string
		errMsg     string
	}
	var rows []rowData
	valid, failed := 0, 0
	for i, record := range records[1:] {
		if len(record) == 0 || (len(record) == 1 && strings.TrimSpace(record[0]) == "") {
			continue
		}
		source := importRowSource(headers, record, mapping)
		normalized, msg := validateGenericImportRow(importType, source)
		status := "valid"
		if msg != "" {
			status = "error"
			failed++
		} else {
			valid++
		}
		rows = append(rows, rowData{i + 2, source, normalized, status, msg})
	}
	if len(rows) == 0 {
		a.fail(w, r, invalid("file", "EMPTY", "The file did not contain data rows."))
		return
	}
	tenantID := principal.ActiveTenant.ID
	jobStatus := "validated"
	if valid == 0 {
		jobStatus = "failed"
	}
	var jobID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO import_jobs
				(tenant_id, import_type, file_name, status, total_rows, valid_rows, error_rows, column_mapping, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
			tenantID, importType, header.Filename, jobStatus, len(rows), valid, failed,
			mappingJSON(mapping), principal.User.ID).Scan(&jobID); err != nil {
			return err
		}
		for _, row := range rows {
			src, _ := json.Marshal(row.source)
			norm, _ := json.Marshal(row.normalized)
			var errMsg *string
			if row.errMsg != "" {
				errMsg = &row.errMsg
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO import_job_rows
					(tenant_id, job_id, row_number, source_json, normalized_json, status, error_message)
				VALUES ($1,$2,$3,$4,$5,$6,$7)`,
				tenantID, jobID, row.rowNumber, src, norm, row.status, errMsg); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &principal.User.ID,
			Action: "import.validated", EntityType: "import_job", EntityID: &jobID,
			After:         map[string]any{"type": importType, "valid": valid, "errors": failed},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	data, err := a.loadImportJob(r, tenantID, jobID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, data, nil)
}

func validateGenericImportRow(importType string, source map[string]string) (map[string]any, string) {
	get := func(key string) string { return strings.TrimSpace(source[key]) }
	switch importType {
	case "suppliers":
		name := get("name")
		if name == "" {
			return nil, "name is required"
		}
		email := strings.ToLower(get("email"))
		if email != "" && !strings.Contains(email, "@") {
			return nil, "email is invalid"
		}
		gstin := strings.ToUpper(get("gstin"))
		if gstin != "" && !gstinPattern.MatchString(gstin) {
			return nil, "GSTIN is invalid"
		}
		terms := 0
		if raw := get("payment_terms_days"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 || n > 3650 {
				return nil, "payment_terms_days is invalid"
			}
			terms = n
		}
		return map[string]any{"code": strings.ToUpper(get("code")), "name": name,
			"phone": get("phone"), "email": email, "gstin": gstin, "payment_terms_days": terms}, ""
	case "products":
		sku := strings.ToUpper(get("sku"))
		name := get("name")
		if sku == "" || name == "" {
			return nil, "sku and name are required"
		}
		productType := get("product_type")
		if productType == "" {
			productType = "goods"
		}
		if productType != "goods" && productType != "service" {
			return nil, "product_type must be goods or service"
		}
		if raw := get("default_sale_rate"); raw != "" {
			if _, err := decimal.NewFromString(raw); err != nil {
				return nil, "default_sale_rate is invalid"
			}
		}
		tax := get("default_tax_rate")
		if tax == "" {
			tax = "0"
		}
		if d, err := decimal.NewFromString(tax); err != nil || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(100)) {
			return nil, "default_tax_rate is invalid"
		}
		return map[string]any{"sku": sku, "name": name, "product_type": productType,
			"description": get("description"), "unit_code": strings.ToUpper(get("unit_code")),
			"default_sale_rate": get("default_sale_rate"), "default_tax_rate": tax}, ""
	case "materials":
		code := strings.ToUpper(get("code"))
		name := get("name")
		if code == "" || name == "" {
			return nil, "code and name are required"
		}
		tracking := get("tracking_mode")
		if tracking == "" {
			tracking = "none"
		}
		if tracking != "none" && tracking != "lot" {
			return nil, "tracking_mode must be none or lot"
		}
		for _, key := range []string{"reorder_level", "reorder_quantity", "standard_cost"} {
			if raw := get(key); raw != "" {
				if d, err := decimal.NewFromString(raw); err != nil || d.IsNegative() {
					return nil, key + " is invalid"
				}
			}
		}
		return map[string]any{"code": code, "name": name, "unit_code": strings.ToUpper(get("unit_code")),
			"tracking_mode": tracking, "reorder_level": get("reorder_level"),
			"reorder_quantity": get("reorder_quantity"), "standard_cost": get("standard_cost")}, ""
	case "orders":
		customer := strings.ToUpper(get("customer_code"))
		if customer == "" || get("description") == "" {
			return nil, "customer_code and description are required"
		}
		if _, err := time.Parse("2006-01-02", get("received_date")); err != nil {
			return nil, "received_date must be YYYY-MM-DD"
		}
		if _, err := time.Parse("2006-01-02", get("promised_delivery_date")); err != nil {
			return nil, "promised_delivery_date must be YYYY-MM-DD"
		}
		qty, err := decimal.NewFromString(get("quantity"))
		if err != nil || qty.LessThanOrEqual(decimal.Zero) {
			return nil, "quantity must be greater than zero"
		}
		rate, err := decimal.NewFromString(get("unit_rate"))
		if err != nil || rate.IsNegative() {
			return nil, "unit_rate is invalid"
		}
		tax := get("tax_rate")
		if tax == "" {
			tax = "0"
		}
		return map[string]any{"order_number": strings.ToUpper(get("order_number")), "customer_code": customer,
			"received_date": get("received_date"), "promised_delivery_date": get("promised_delivery_date"),
			"description": get("description"), "quantity": qty.String(), "unit_rate": rate.String(), "tax_rate": tax,
			"priority": get("priority")}, ""
	case "invoices":
		customer := strings.ToUpper(get("customer_code"))
		if customer == "" || get("description") == "" {
			return nil, "customer_code and description are required"
		}
		if _, err := time.Parse("2006-01-02", get("invoice_date")); err != nil {
			return nil, "invoice_date must be YYYY-MM-DD"
		}
		if _, err := time.Parse("2006-01-02", get("due_date")); err != nil {
			return nil, "due_date must be YYYY-MM-DD"
		}
		qty, err := decimal.NewFromString(get("quantity"))
		if err != nil || qty.LessThanOrEqual(decimal.Zero) {
			return nil, "quantity must be greater than zero"
		}
		rate, err := decimal.NewFromString(get("unit_rate"))
		if err != nil || rate.IsNegative() {
			return nil, "unit_rate is invalid"
		}
		tax := get("tax_rate")
		if tax == "" {
			tax = "0"
		}
		return map[string]any{"invoice_number": strings.ToUpper(get("invoice_number")), "customer_code": customer,
			"invoice_date": get("invoice_date"), "due_date": get("due_date"), "description": get("description"),
			"quantity": qty.String(), "unit_rate": rate.String(), "tax_rate": tax}, ""
	case "goods_receipts":
		po := strings.ToUpper(get("po_number"))
		material := strings.ToUpper(get("material_code"))
		location := strings.ToUpper(get("location_code"))
		if po == "" || material == "" || location == "" {
			return nil, "po_number, material_code and location_code are required"
		}
		if _, err := time.Parse("2006-01-02", get("received_date")); err != nil {
			return nil, "received_date must be YYYY-MM-DD"
		}
		received, err := decimal.NewFromString(get("received_quantity"))
		if err != nil || received.LessThanOrEqual(decimal.Zero) {
			return nil, "received_quantity must be greater than zero"
		}
		acceptedRaw := get("accepted_quantity")
		if acceptedRaw == "" {
			acceptedRaw = get("received_quantity")
		}
		accepted, err := decimal.NewFromString(acceptedRaw)
		if err != nil || accepted.IsNegative() || accepted.GreaterThan(received) {
			return nil, "accepted_quantity is invalid"
		}
		return map[string]any{"po_number": po, "material_code": material, "location_code": location,
			"received_date": get("received_date"), "received_quantity": received.String(),
			"accepted_quantity": accepted.String(), "unit_cost": get("unit_cost"), "lot_number": get("lot_number")}, ""
	case "opening_stock":
		material := strings.ToUpper(get("material_code"))
		location := strings.ToUpper(get("location_code"))
		if material == "" || location == "" {
			return nil, "material_code and location_code are required"
		}
		qty, err := decimal.NewFromString(get("quantity"))
		if err != nil || qty.LessThanOrEqual(decimal.Zero) {
			return nil, "quantity must be greater than zero"
		}
		cost := get("unit_cost")
		if cost != "" {
			if d, err := decimal.NewFromString(cost); err != nil || d.IsNegative() {
				return nil, "unit_cost is invalid"
			}
		}
		return map[string]any{"material_code": material, "location_code": location,
			"quantity": qty.String(), "unit_cost": cost, "lot_number": get("lot_number")}, ""
	}
	return nil, "unsupported import type"
}

func (a *API) confirmGenericImport(r *http.Request, p identity.Principal, jobID, importType string) (int, int, error) {
	tenantID := p.ActiveTenant.ID
	imported, failed := 0, 0
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, normalized_json FROM import_job_rows
			WHERE tenant_id=$1 AND job_id=$2 AND status='valid' ORDER BY row_number`, tenantID, jobID)
		if err != nil {
			return err
		}
		type row struct {
			id   string
			data map[string]any
		}
		var list []row
		for rows.Next() {
			var id string
			var raw []byte
			if err := rows.Scan(&id, &raw); err != nil {
				rows.Close()
				return err
			}
			var data map[string]any
			_ = json.Unmarshal(raw, &data)
			list = append(list, row{id, data})
		}
		rows.Close()
		for _, item := range list {
			var err error
			var entityID string
			switch importType {
			case "suppliers":
				entityID, err = insertImportedSupplier(r, tx, tenantID, p, item.data)
			case "products":
				entityID, err = insertImportedProduct(r, tx, tenantID, p, item.data)
			case "materials":
				entityID, err = insertImportedMaterial(r, tx, tenantID, p, item.data)
			case "orders":
				entityID, err = insertImportedOrder(r, tx, tenantID, p, item.data)
			case "invoices":
				entityID, err = insertImportedInvoice(r, tx, tenantID, p, item.data)
			case "goods_receipts":
				entityID, err = insertImportedGoodsReceipt(r, tx, tenantID, p, item.data)
			case "opening_stock":
				entityID, err = insertImportedOpeningStock(r, tx, tenantID, p, item.data)
			default:
				err = invalid("type", "INVALID", "Unsupported import type.")
			}
			if err != nil {
				if identity.IsUniqueViolation(err) {
					if _, e := tx.Exec(r.Context(), `
						UPDATE import_job_rows SET status='error', error_message='duplicate code or sku'
						WHERE tenant_id=$1 AND id=$2`, tenantID, item.id); e != nil {
						return e
					}
					failed++
					continue
				}
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE import_job_rows SET status='imported' WHERE tenant_id=$1 AND id=$2`,
				tenantID, item.id); err != nil {
				return err
			}
			if entityID != "" {
				if err := recordImportEntity(r, tx, tenantID, jobID, item.id, importType, entityID); err != nil {
					return err
				}
			}
			imported++
		}
		status := "completed"
		if imported == 0 {
			status = "failed"
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE import_jobs SET status=$3, imported_rows=$4, error_rows=error_rows+$5, completed_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, jobID, status, imported, failed); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "import.completed", EntityType: "import_job", EntityID: &jobID,
			After:         map[string]any{"type": importType, "imported": imported, "failed": failed},
			CorrelationID: correlationID(r.Context()),
		})
	})
	return imported, failed, err
}

func insertImportedSupplier(r *http.Request, tx pgx.Tx, tenantID string, p identity.Principal, data map[string]any) (string, error) {
	code, _ := data["code"].(string)
	if code == "" {
		generated, err := numbering.Next(r.Context(), tx, tenantID, "supplier", "SUP-", 5)
		if err != nil {
			return "", err
		}
		code = generated
	}
	terms, _ := data["payment_terms_days"].(float64)
	var id string
	err := tx.QueryRow(r.Context(), `
		INSERT INTO suppliers (tenant_id, code, name, phone, email, gstin, payment_terms_days, created_by)
		VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),$7,$8) RETURNING id`,
		tenantID, code, data["name"], data["phone"], data["email"], data["gstin"], int(terms), p.User.ID).Scan(&id)
	return id, err
}

func insertImportedProduct(r *http.Request, tx pgx.Tx, tenantID string, p identity.Principal, data map[string]any) (string, error) {
	var unitID *string
	if code, _ := data["unit_code"].(string); code != "" {
		_ = tx.QueryRow(r.Context(), `SELECT id FROM units_of_measure WHERE tenant_id=$1 AND code=$2`,
			tenantID, code).Scan(&unitID)
	}
	var id string
	err := tx.QueryRow(r.Context(), `
		INSERT INTO products (tenant_id, sku, name, product_type, description, base_unit_id,
		 default_sale_rate, default_tax_rate, created_by)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),$6,NULLIF($7,'')::numeric,$8,$9) RETURNING id`,
		tenantID, data["sku"], data["name"], data["product_type"], data["description"], unitID,
		data["default_sale_rate"], data["default_tax_rate"], p.User.ID).Scan(&id)
	return id, err
}

func insertImportedMaterial(r *http.Request, tx pgx.Tx, tenantID string, p identity.Principal, data map[string]any) (string, error) {
	var unitID *string
	if code, _ := data["unit_code"].(string); code != "" {
		_ = tx.QueryRow(r.Context(), `SELECT id FROM units_of_measure WHERE tenant_id=$1 AND code=$2`,
			tenantID, code).Scan(&unitID)
	}
	value := func(key, fallback string) string {
		if v, _ := data[key].(string); v != "" {
			return v
		}
		return fallback
	}
	var id string
	err := tx.QueryRow(r.Context(), `
		INSERT INTO materials (tenant_id, code, name, base_unit_id, tracking_mode,
		 reorder_level, reorder_quantity, standard_cost, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		tenantID, data["code"], data["name"], unitID, data["tracking_mode"],
		value("reorder_level", "0"), value("reorder_quantity", "0"), value("standard_cost", "0"), p.User.ID).Scan(&id)
	return id, err
}

func insertImportedOpeningStock(r *http.Request, tx pgx.Tx, tenantID string, p identity.Principal, data map[string]any) (string, error) {
	var materialID, locationID string
	if err := tx.QueryRow(r.Context(), `SELECT id FROM materials WHERE tenant_id=$1 AND code=$2`,
		tenantID, data["material_code"]).Scan(&materialID); err != nil {
		return "", invalid("material_code", "NOT_FOUND", "Material code was not found.")
	}
	if err := tx.QueryRow(r.Context(), `SELECT id FROM warehouses WHERE tenant_id=$1 AND code=$2`,
		tenantID, data["location_code"]).Scan(&locationID); err != nil {
		return "", invalid("location_code", "NOT_FOUND", "Warehouse code was not found.")
	}
	lotNumber, _ := data["lot_number"].(string)
	lotID, err := resolveLot(r.Context(), tx, tenantID, materialID, lotNumber)
	if err != nil {
		return "", err
	}
	qty := decimal.RequireFromString(data["quantity"].(string))
	cost := decimal.Zero
	if raw, _ := data["unit_cost"].(string); raw != "" {
		cost, _ = decimal.NewFromString(raw)
	}
	number, err := numbering.Next(r.Context(), tx, tenantID, "inventory_txn", "TXN-", 6)
	if err != nil {
		return "", err
	}
	var txnID string
	if err := tx.QueryRow(r.Context(), `
		INSERT INTO inventory_transactions
			(tenant_id, transaction_number, transaction_type, transaction_date, source_document_type,
			 notes, posted_at, posted_by)
		VALUES ($1,$2,'opening',CURRENT_DATE,'import','Opening stock import',now(),$3) RETURNING id`,
		tenantID, number, p.User.ID).Scan(&txnID); err != nil {
		return "", err
	}
	onHand, reserved, err := lockBalance(r.Context(), tx, tenantID, materialID, locationID, lotID)
	if err != nil {
		return "", err
	}
	if err := setBalance(r.Context(), tx, tenantID, materialID, locationID, lotID, onHand.Add(qty), reserved); err != nil {
		return "", err
	}
	_, err = tx.Exec(r.Context(), `
		INSERT INTO inventory_transaction_lines
			(tenant_id, transaction_id, material_id, lot_id, to_location_id, quantity,
			 base_quantity, unit_cost, value, line_type)
		VALUES ($1,$2,$3,$4,$5,$6,$6,$7,$8,'opening')`,
		tenantID, txnID, materialID, lotID, locationID, qty.String(), cost.StringFixed(4),
		cost.Mul(qty).StringFixed(4))
	return txnID, err
}

func insertImportedOrder(r *http.Request, tx pgx.Tx, tenantID string, p identity.Principal, data map[string]any) (string, error) {
	customerCode, _ := data["customer_code"].(string)
	var customerID string
	if err := tx.QueryRow(r.Context(), `SELECT id FROM customers WHERE tenant_id=$1 AND code=$2`,
		tenantID, customerCode).Scan(&customerID); err != nil {
		return "", invalid("customer_code", "NOT_FOUND", "Customer code "+customerCode+" was not found.")
	}
	number, _ := data["order_number"].(string)
	if number == "" {
		generated, err := numbering.Next(r.Context(), tx, tenantID, "order", "ORD-", 5)
		if err != nil {
			return "", err
		}
		number = generated
	}
	received, _ := time.Parse("2006-01-02", data["received_date"].(string))
	promised, _ := time.Parse("2006-01-02", data["promised_delivery_date"].(string))
	qty := decimal.RequireFromString(data["quantity"].(string))
	rate := decimal.RequireFromString(data["unit_rate"].(string))
	taxRate := decimal.RequireFromString(data["tax_rate"].(string))
	subtotal := qty.Mul(rate)
	tax := subtotal.Mul(taxRate).Div(decimal.NewFromInt(100))
	total := subtotal.Add(tax)
	priority, _ := data["priority"].(string)
	if priority == "" {
		priority = "normal"
	}
	var orderID string
	if err := tx.QueryRow(r.Context(), `
		INSERT INTO sales_orders
			(tenant_id, order_number, customer_id, received_date, promised_delivery_date, status, priority,
			 currency, subtotal, tax_total, grand_total, created_by, updated_by)
		VALUES ($1,$2,$3,$4,$5,'confirmed',$6,$7,$8,$9,$10,$11,$11) RETURNING id`,
		tenantID, number, customerID, received, promised, priority, p.ActiveTenant.Currency,
		subtotal.StringFixed(4), tax.StringFixed(4), total.StringFixed(4), p.User.ID).Scan(&orderID); err != nil {
		return "", err
	}
	_, err := tx.Exec(r.Context(), `
		INSERT INTO sales_order_lines
			(tenant_id, order_id, description, quantity, unit, unit_rate, tax_rate,
			 line_subtotal, tax_amount, line_total, sort_order)
		VALUES ($1,$2,$3,$4,'pcs',$5,$6,$7,$8,$9,0)`,
		tenantID, orderID, data["description"], qty.String(), rate.String(), taxRate.String(),
		subtotal.StringFixed(4), tax.StringFixed(4), total.StringFixed(4))
	return orderID, err
}

func insertImportedInvoice(r *http.Request, tx pgx.Tx, tenantID string, p identity.Principal, data map[string]any) (string, error) {
	customerCode, _ := data["customer_code"].(string)
	var customerID, customerName string
	var customerGSTIN *string
	var gstApplicable bool
	if err := tx.QueryRow(r.Context(), `SELECT id, name, gstin, gst_applicable FROM customers WHERE tenant_id=$1 AND code=$2`,
		tenantID, customerCode).Scan(&customerID, &customerName, &customerGSTIN, &gstApplicable); err != nil {
		return "", invalid("customer_code", "NOT_FOUND", "Customer code "+customerCode+" was not found.")
	}
	number, _ := data["invoice_number"].(string)
	if number == "" {
		generated, err := numbering.Next(r.Context(), tx, tenantID, "invoice", "INV-", 5)
		if err != nil {
			return "", err
		}
		number = generated
	}
	invoiceDate, _ := time.Parse("2006-01-02", data["invoice_date"].(string))
	dueDate, _ := time.Parse("2006-01-02", data["due_date"].(string))
	qty := decimal.RequireFromString(data["quantity"].(string))
	rate := decimal.RequireFromString(data["unit_rate"].(string))
	taxRate := decimal.RequireFromString(data["tax_rate"].(string))
	if !gstApplicable {
		taxRate = decimal.Zero
	}
	subtotal := qty.Mul(rate)
	tax := subtotal.Mul(taxRate).Div(decimal.NewFromInt(100))
	raw := subtotal.Add(tax)
	total := raw.Round(0)
	roundOff := total.Sub(raw)
	var invoiceID string
	if err := tx.QueryRow(r.Context(), `
		INSERT INTO sales_invoices
			(tenant_id, invoice_number, customer_id, invoice_date, due_date, status, currency,
			 customer_name, customer_gstin, subtotal, tax_total, round_off, grand_total, created_by)
		VALUES ($1,$2,$3,$4,$5,'draft',$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id`,
		tenantID, number, customerID, invoiceDate, dueDate, p.ActiveTenant.Currency,
		customerName, customerGSTIN, subtotal.StringFixed(4), tax.StringFixed(4),
		roundOff.StringFixed(4), total.StringFixed(4), p.User.ID).Scan(&invoiceID); err != nil {
		return "", err
	}
	_, err := tx.Exec(r.Context(), `
		INSERT INTO sales_invoice_lines
			(tenant_id, invoice_id, description, quantity, unit, unit_rate, tax_rate,
			 taxable_amount, tax_amount, line_total, sort_order)
		VALUES ($1,$2,$3,$4,'pcs',$5,$6,$7,$8,$9,0)`,
		tenantID, invoiceID, data["description"], qty.String(), rate.String(), taxRate.String(),
		subtotal.StringFixed(4), tax.StringFixed(4), raw.StringFixed(4))
	return invoiceID, err
}

func insertImportedGoodsReceipt(r *http.Request, tx pgx.Tx, tenantID string, p identity.Principal, data map[string]any) (string, error) {
	poNumber, _ := data["po_number"].(string)
	materialCode, _ := data["material_code"].(string)
	locationCode, _ := data["location_code"].(string)
	var poID, supplierID string
	if err := tx.QueryRow(r.Context(), `SELECT id, supplier_id FROM purchase_orders WHERE tenant_id=$1 AND po_number=$2 AND status NOT IN ('cancelled','closed')`,
		tenantID, poNumber).Scan(&poID, &supplierID); err != nil {
		return "", invalid("po_number", "NOT_FOUND", "Purchase order "+poNumber+" was not found.")
	}
	var materialID, unitID string
	if err := tx.QueryRow(r.Context(), `SELECT id, COALESCE(base_unit_id::text,'') FROM materials WHERE tenant_id=$1 AND code=$2`,
		tenantID, materialCode).Scan(&materialID, &unitID); err != nil {
		return "", invalid("material_code", "NOT_FOUND", "Material code "+materialCode+" was not found.")
	}
	var locationID string
	if err := tx.QueryRow(r.Context(), `SELECT id FROM warehouses WHERE tenant_id=$1 AND code=$2`,
		tenantID, locationCode).Scan(&locationID); err != nil {
		return "", invalid("location_code", "NOT_FOUND", "Warehouse code "+locationCode+" was not found.")
	}
	var poLineID string
	var ordered, receivedAlready decimal.Decimal
	var unitRate decimal.Decimal
	if err := tx.QueryRow(r.Context(), `
		SELECT id, quantity, received_quantity, unit_rate FROM purchase_order_lines
		WHERE tenant_id=$1 AND purchase_order_id=$2 AND material_id=$3 ORDER BY sort_order LIMIT 1`,
		tenantID, poID, materialID).Scan(&poLineID, &ordered, &receivedAlready, &unitRate); err != nil {
		return "", invalid("material_code", "NOT_FOUND", "Material is not on this purchase order.")
	}
	received := decimal.RequireFromString(data["received_quantity"].(string))
	accepted := decimal.RequireFromString(data["accepted_quantity"].(string))
	if receivedAlready.Add(received).GreaterThan(ordered) {
		return "", invalid("received_quantity", "OVER_RECEIPT", "Received quantity exceeds the remaining purchase order quantity.")
	}
	unitCost := unitRate
	if raw, _ := data["unit_cost"].(string); raw != "" {
		unitCost = decimal.RequireFromString(raw)
	}
	date, _ := time.Parse("2006-01-02", data["received_date"].(string))
	lotNumber, _ := data["lot_number"].(string)
	lotID, err := resolveLot(r.Context(), tx, tenantID, materialID, lotNumber)
	if err != nil {
		return "", err
	}
	number, err := numbering.Next(r.Context(), tx, tenantID, "goods_receipt", "GRN-", 5)
	if err != nil {
		return "", err
	}
	var grnID string
	if err := tx.QueryRow(r.Context(), `
		INSERT INTO goods_receipts
			(tenant_id, grn_number, purchase_order_id, supplier_id, received_date, status, created_by, posted_by, posted_at)
		VALUES ($1,$2,$3,$4,$5,'posted',$6,$6,now()) RETURNING id`,
		tenantID, number, poID, supplierID, date, p.User.ID).Scan(&grnID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(r.Context(), `
		INSERT INTO goods_receipt_lines
			(tenant_id, goods_receipt_id, purchase_order_line_id, material_id, lot_id, location_id,
			 received_quantity, accepted_quantity, rejected_quantity, unit_id, unit_cost)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')::uuid,$11)`,
		tenantID, grnID, poLineID, materialID, lotID, locationID, received.String(), accepted.String(),
		received.Sub(accepted).String(), unitID, unitCost.StringFixed(4)); err != nil {
		return "", err
	}
	if accepted.IsPositive() {
		onHand, reserved, err := lockBalance(r.Context(), tx, tenantID, materialID, locationID, lotID)
		if err != nil {
			return "", err
		}
		if err := setBalance(r.Context(), tx, tenantID, materialID, locationID, lotID, onHand.Add(accepted), reserved); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(r.Context(), `
		UPDATE purchase_order_lines SET received_quantity=received_quantity+$4
		WHERE tenant_id=$1 AND purchase_order_id=$2 AND id=$3`,
		tenantID, poID, poLineID, received.String()); err != nil {
		return "", err
	}
	var outstanding int
	if err := tx.QueryRow(r.Context(), `
		SELECT count(*) FROM purchase_order_lines WHERE tenant_id=$1 AND purchase_order_id=$2 AND received_quantity < quantity`,
		tenantID, poID).Scan(&outstanding); err != nil {
		return "", err
	}
	status := "received"
	if outstanding > 0 {
		status = "partially_received"
	}
	_, err = tx.Exec(r.Context(), `UPDATE purchase_orders SET status=$3, version=version+1 WHERE tenant_id=$1 AND id=$2`,
		tenantID, poID, status)
	return grnID, err
}
