package httpapi

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

var importFieldSpecs = map[string][]struct {
	Key      string
	Required bool
}{
	"customers": {{"code", false}, {"name", true}, {"phone", false}, {"email", false},
		{"gstin", false}, {"credit_limit", false}, {"payment_terms_days", false}, {"notes", false}},
	"suppliers": {{"code", false}, {"name", true}, {"phone", false}, {"email", false},
		{"gstin", false}, {"payment_terms_days", false}},
	"products": {{"sku", true}, {"name", true}, {"product_type", false}, {"description", false},
		{"unit_code", false}, {"default_sale_rate", false}, {"default_tax_rate", false}},
	"materials": {{"code", true}, {"name", true}, {"unit_code", false}, {"tracking_mode", false},
		{"reorder_level", false}, {"reorder_quantity", false}, {"standard_cost", false}},
	"opening_stock": {{"material_code", true}, {"location_code", true}, {"quantity", true},
		{"unit_cost", false}, {"lot_number", false}},
	"orders": {{"order_number", false}, {"customer_code", true}, {"received_date", true},
		{"promised_delivery_date", true}, {"description", true}, {"quantity", true},
		{"unit_rate", true}, {"tax_rate", false}, {"priority", false}},
	"invoices": {{"invoice_number", false}, {"customer_code", true}, {"invoice_date", true},
		{"due_date", true}, {"description", true}, {"quantity", true}, {"unit_rate", true},
		{"tax_rate", false}},
	"goods_receipts": {{"po_number", true}, {"material_code", true}, {"location_code", true},
		{"received_date", true}, {"received_quantity", true}, {"accepted_quantity", false},
		{"unit_cost", false}, {"lot_number", false}},
}

var importHeaderAliases = map[string]string{
	"fullname": "name", "customername": "name", "suppliername": "name", "materialname": "name",
	"productname": "name", "emailaddress": "email", "mail": "email", "phonenumber": "phone",
	"mobile": "phone", "gstnumber": "gstin", "gstno": "gstin", "skucode": "sku",
	"customercode": "customer_code", "customerno": "customer_code", "invoiceno": "invoice_number",
	"invoicenumber": "invoice_number", "pono": "po_number", "ponumber": "po_number",
	"materialcode": "material_code", "locationcode": "location_code", "warehousecode": "location_code",
	"receiveddate": "received_date", "invoicedate": "invoice_date", "duedate": "due_date",
	"promiseddeliverydate": "promised_delivery_date", "deliverydate": "promised_delivery_date",
	"quantity": "quantity", "qty": "quantity", "unitrate": "unit_rate", "rate": "unit_rate",
	"taxrate": "tax_rate", "gstrate": "tax_rate", "receivedquantity": "received_quantity",
	"acceptedquantity": "accepted_quantity", "unitcost": "unit_cost", "cost": "unit_cost",
}

func normalizeImportHeader(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func suggestImportMapping(importType string, headers []string) map[string]string {
	lookup := map[string]string{}
	for _, header := range headers {
		lookup[normalizeImportHeader(header)] = header
	}
	suggested := map[string]string{}
	for _, field := range importFieldSpecs[importType] {
		key := normalizeImportHeader(field.Key)
		if header, ok := lookup[key]; ok {
			suggested[field.Key] = header
			continue
		}
		for alias, target := range importHeaderAliases {
			if target == field.Key {
				if header, ok := lookup[alias]; ok {
					suggested[field.Key] = header
					break
				}
			}
		}
	}
	return suggested
}

func (a *API) handlePreviewImport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "data.import") {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		a.fail(w, r, invalid("file", "TOO_LARGE", "Upload a CSV or XLSX file up to 10 MB."))
		return
	}
	importType := strings.TrimSpace(r.FormValue("type"))
	if _, ok := importFieldSpecs[importType]; !ok {
		a.fail(w, r, invalid("type", "INVALID", "Choose a supported import type."))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		a.fail(w, r, invalid("file", "REQUIRED", "Select a file."))
		return
	}
	defer file.Close()
	records, err := readImportRows(file, header.Filename)
	if err != nil || len(records) == 0 {
		a.fail(w, r, invalid("file", "INVALID_FILE", "Upload a CSV or XLSX file with a header row."))
		return
	}
	headers := make([]string, 0, len(records[0]))
	seen := map[string]bool{}
	for _, value := range records[0] {
		value = strings.TrimSpace(value)
		if value == "" || seen[strings.ToLower(value)] {
			continue
		}
		seen[strings.ToLower(value)] = true
		headers = append(headers, value)
	}
	if len(headers) == 0 {
		a.fail(w, r, invalid("file", "INVALID_FILE", "The header row is empty."))
		return
	}
	suggested := suggestImportMapping(importType, headers)
	fields := []map[string]any{}
	for _, field := range importFieldSpecs[importType] {
		fields = append(fields, map[string]any{"key": field.Key, "required": field.Required,
			"suggested_column": suggested[field.Key]})
	}
	samples := []map[string]string{}
	for _, record := range records[1:] {
		if len(samples) >= 5 {
			break
		}
		if len(record) == 0 || (len(record) == 1 && strings.TrimSpace(record[0]) == "") {
			continue
		}
		row := map[string]string{}
		for i, value := range record {
			if i < len(records[0]) {
				row[strings.TrimSpace(records[0][i])] = strings.TrimSpace(value)
			}
		}
		samples = append(samples, row)
	}
	writeData(w, http.StatusOK, map[string]any{
		"file_name": header.Filename, "import_type": importType, "headers": headers,
		"fields": fields, "suggested_mapping": suggested, "sample_rows": samples,
		"total_rows": len(records) - 1,
	}, nil)
}

func (a *API) handleRollbackImport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "data.import") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var status string
	var rollbackStatus *string
	if err := a.pool.QueryRow(r.Context(), `SELECT status, rollback_status FROM import_jobs WHERE tenant_id=$1 AND id=$2`,
		tenantID, id).Scan(&status, &rollbackStatus); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if rollbackStatus != nil && *rollbackStatus == "rolled_back" {
		a.fail(w, r, invalid("status", "ALREADY_ROLLED_BACK", "This import has already been rolled back."))
		return
	}
	if status != "completed" && status != "failed" {
		a.fail(w, r, invalid("status", "INVALID_STATE", "Only completed or failed imports can be rolled back."))
		return
	}
	rolledBack, failed := 0, 0
	failures := []string{}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, entity_type, entity_id FROM import_job_entities
			WHERE tenant_id=$1 AND job_id=$2 ORDER BY created_at DESC, id DESC`, tenantID, id)
		if err != nil {
			return err
		}
		type entity struct{ id, entityType, entityID string }
		var entities []entity
		for rows.Next() {
			var item entity
			if err := rows.Scan(&item.id, &item.entityType, &item.entityID); err != nil {
				rows.Close()
				return err
			}
			entities = append(entities, item)
		}
		rows.Close()
		for _, item := range entities {
			savepoint, err := tx.Begin(r.Context())
			if err != nil {
				return err
			}
			if err := rollbackImportEntity(r, savepoint, tenantID, item.entityType, item.entityID); err != nil {
				_ = savepoint.Rollback(r.Context())
				failed++
				if len(failures) < 5 {
					failures = append(failures, fmt.Sprintf("%s %s: %s", item.entityType, item.entityID, err.Error()))
				}
				continue
			}
			if err := savepoint.Commit(r.Context()); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `DELETE FROM import_job_entities WHERE id=$1`, item.id); err != nil {
				return err
			}
			rolledBack++
		}
		rollbackResult := "rolled_back"
		message := fmt.Sprintf("Rolled back %d imported record(s).", rolledBack)
		if failed > 0 {
			rollbackResult = "partial"
			message = fmt.Sprintf("Rolled back %d record(s); %d could not be removed: %s",
				rolledBack, failed, strings.Join(failures, "; "))
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE import_jobs SET rollback_status=$3::varchar, rolled_back_at=now(), rollback_message=$4,
			  status=CASE WHEN $3::text='rolled_back' THEN 'cancelled' ELSE status END
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, rollbackResult, message); err != nil {
			return err
		}
		if rollbackResult == "rolled_back" {
			if _, err := tx.Exec(r.Context(), `
				UPDATE import_job_rows SET status='skipped' WHERE tenant_id=$1 AND job_id=$2 AND status='imported'`,
				tenantID, id); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "import.rolled_back", EntityType: "import_job", EntityID: &id,
			After:         map[string]any{"rolled_back": rolledBack, "failed": failed},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	data, err := a.loadImportJob(r, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	data["rollback"] = map[string]any{"rolled_back": rolledBack, "failed": failed,
		"errors": failures}
	writeData(w, http.StatusOK, data, nil)
}

func rollbackImportEntity(r *http.Request, tx pgx.Tx, tenantID, entityType, entityID string) error {
	ctx := r.Context()
	switch entityType {
	case "customers":
		_, err := tx.Exec(ctx, `DELETE FROM customers WHERE tenant_id=$1 AND id=$2`, tenantID, entityID)
		return err
	case "suppliers":
		_, err := tx.Exec(ctx, `DELETE FROM suppliers WHERE tenant_id=$1 AND id=$2`, tenantID, entityID)
		return err
	case "products":
		_, err := tx.Exec(ctx, `DELETE FROM products WHERE tenant_id=$1 AND id=$2`, tenantID, entityID)
		return err
	case "materials":
		_, err := tx.Exec(ctx, `DELETE FROM materials WHERE tenant_id=$1 AND id=$2`, tenantID, entityID)
		return err
	case "orders":
		if _, err := tx.Exec(ctx, `DELETE FROM sales_order_lines WHERE tenant_id=$1 AND order_id=$2`, tenantID, entityID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM sales_orders WHERE tenant_id=$1 AND id=$2`, tenantID, entityID)
		return err
	case "invoices":
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM sales_invoices WHERE tenant_id=$1 AND id=$2`,
			tenantID, entityID).Scan(&status); err != nil {
			return err
		}
		if status != "draft" {
			return fmt.Errorf("invoice is %s and can no longer be rolled back", status)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sales_invoice_lines WHERE tenant_id=$1 AND invoice_id=$2`, tenantID, entityID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM sales_invoices WHERE tenant_id=$1 AND id=$2`, tenantID, entityID)
		return err
	case "opening_stock":
		return rollbackOpeningStock(r, tx, tenantID, entityID)
	case "goods_receipts":
		return rollbackGoodsReceipt(r, tx, tenantID, entityID)
	}
	return fmt.Errorf("unsupported entity type %s", entityType)
}

func rollbackOpeningStock(r *http.Request, tx pgx.Tx, tenantID, txnID string) error {
	ctx := r.Context()
	rows, err := tx.Query(ctx, `
		SELECT material_id, COALESCE(lot_id::text,''), to_location_id, quantity
		FROM inventory_transaction_lines
		WHERE tenant_id=$1 AND transaction_id=$2`, tenantID, txnID)
	if err != nil {
		return err
	}
	type line struct {
		materialID, lotID, locationID string
		quantity                      decimal.Decimal
	}
	var lines []line
	for rows.Next() {
		var item line
		if err := rows.Scan(&item.materialID, &item.lotID, &item.locationID, &item.quantity); err != nil {
			rows.Close()
			return err
		}
		lines = append(lines, item)
	}
	rows.Close()
	for _, item := range lines {
		onHand, reserved, err := lockBalance(ctx, tx, tenantID, item.materialID, item.locationID, item.lotID)
		if err != nil {
			return err
		}
		next := onHand.Sub(item.quantity)
		if next.IsNegative() {
			return fmt.Errorf("stock has already been consumed from this opening balance")
		}
		if err := setBalance(ctx, tx, tenantID, item.materialID, item.locationID, item.lotID, next, reserved); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM inventory_transaction_lines WHERE tenant_id=$1 AND transaction_id=$2`, tenantID, txnID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM inventory_transactions WHERE tenant_id=$1 AND id=$2`, tenantID, txnID)
	return err
}

func rollbackGoodsReceipt(r *http.Request, tx pgx.Tx, tenantID, grnID string) error {
	ctx := r.Context()
	var poID string
	if err := tx.QueryRow(ctx, `SELECT purchase_order_id FROM goods_receipts WHERE tenant_id=$1 AND id=$2`,
		tenantID, grnID).Scan(&poID); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT material_id, COALESCE(lot_id::text,''), location_id, accepted_quantity,
		       received_quantity, purchase_order_line_id
		FROM goods_receipt_lines WHERE tenant_id=$1 AND goods_receipt_id=$2`, tenantID, grnID)
	if err != nil {
		return err
	}
	type line struct {
		materialID, lotID, locationID, poLineID string
		accepted, received                      decimal.Decimal
	}
	var lines []line
	for rows.Next() {
		var item line
		if err := rows.Scan(&item.materialID, &item.lotID, &item.locationID, &item.accepted,
			&item.received, &item.poLineID); err != nil {
			rows.Close()
			return err
		}
		lines = append(lines, item)
	}
	rows.Close()
	for _, item := range lines {
		if item.accepted.IsPositive() {
			onHand, reserved, err := lockBalance(ctx, tx, tenantID, item.materialID, item.locationID, item.lotID)
			if err != nil {
				return err
			}
			next := onHand.Sub(item.accepted)
			if next.IsNegative() {
				return fmt.Errorf("received stock has already been consumed")
			}
			if err := setBalance(ctx, tx, tenantID, item.materialID, item.locationID, item.lotID, next, reserved); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE purchase_order_lines SET received_quantity=GREATEST(received_quantity-$4, 0)
			WHERE tenant_id=$1 AND purchase_order_id=$2 AND id=$3`,
			tenantID, poID, item.poLineID, item.received.String()); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM goods_receipt_lines WHERE tenant_id=$1 AND goods_receipt_id=$2`, tenantID, grnID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM goods_receipts WHERE tenant_id=$1 AND id=$2`, tenantID, grnID); err != nil {
		return err
	}
	var outstanding int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM purchase_order_lines WHERE tenant_id=$1 AND purchase_order_id=$2 AND received_quantity < quantity`,
		tenantID, poID).Scan(&outstanding); err != nil {
		return err
	}
	status := "received"
	if outstanding > 0 {
		status = "partially_received"
	}
	if _, err := tx.Exec(ctx, `UPDATE purchase_orders SET status=$3, version=version+1 WHERE tenant_id=$1 AND id=$2`,
		tenantID, poID, status); err != nil {
		return err
	}
	return nil
}
