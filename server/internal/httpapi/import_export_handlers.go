package httpapi

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"github.com/xuri/excelize/v2"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

type importJob struct {
	ID              string     `json:"id"`
	ImportType      string     `json:"import_type"`
	FileName        string     `json:"file_name"`
	Status          string     `json:"status"`
	TotalRows       int        `json:"total_rows"`
	ValidRows       int        `json:"valid_rows"`
	ErrorRows       int        `json:"error_rows"`
	ImportedRows    int        `json:"imported_rows"`
	ColumnMapping   any        `json:"column_mapping,omitempty"`
	RollbackStatus  *string    `json:"rollback_status,omitempty"`
	RolledBackAt    *time.Time `json:"rolled_back_at,omitempty"`
	RollbackMessage *string    `json:"rollback_message,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	CompletedAt     *time.Time `json:"completed_at,omitempty"`
}

func (a *API) handleImportCustomers(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "data.import") {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		a.fail(w, r, invalid("file", "TOO_LARGE", "Upload a CSV file up to 10 MB."))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		a.fail(w, r, invalid("file", "REQUIRED", "Select a CSV file."))
		return
	}
	defer file.Close()
	records, err := readImportRows(file, header.Filename)
	if err != nil || len(records) < 2 {
		a.fail(w, r, invalid("file", "INVALID_FILE", "Upload a CSV or XLSX file with a header and at least one data row."))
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
	if _, ok := headers["name"]; !ok && mapping["name"] == "" {
		a.fail(w, r, invalid("file", "MISSING_COLUMN", "Map a column to the customer name field."))
		return
	}
	value := func(source map[string]string, key string) string {
		return strings.TrimSpace(source[key])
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
		name := value(source, "name")
		code := strings.ToUpper(value(source, "code"))
		email := strings.ToLower(value(source, "email"))
		gstin := strings.ToUpper(value(source, "gstin"))
		credit := value(source, "credit_limit")
		termsRaw := value(source, "payment_terms_days")
		terms := 0
		msg := ""
		if name == "" {
			msg = "name is required"
		} else if email != "" && !strings.Contains(email, "@") {
			msg = "email is invalid"
		} else if gstin != "" && !gstinPattern.MatchString(gstin) {
			msg = "GSTIN is invalid"
		} else if credit != "" {
			if v, err := decimal.NewFromString(credit); err != nil || v.IsNegative() {
				msg = "credit_limit is invalid"
			}
		}
		if msg == "" && termsRaw != "" {
			if n, err := strconv.Atoi(termsRaw); err != nil || n < 0 || n > 3650 {
				msg = "payment_terms_days is invalid"
			} else {
				terms = n
			}
		}
		normalized := map[string]any{
			"code": code, "name": name, "phone": value(source, "phone"), "email": email,
			"gstin": gstin, "credit_limit": credit, "payment_terms_days": terms,
			"notes": value(source, "notes"),
		}
		status := "valid"
		if msg != "" {
			status = "error"
			failed++
		} else {
			valid++
		}
		rows = append(rows, rowData{rowNumber: i + 2, source: source, normalized: normalized, status: status, errMsg: msg})
	}
	if len(rows) == 0 {
		a.fail(w, r, invalid("file", "EMPTY", "CSV did not contain any data rows."))
		return
	}

	tenantID := p.ActiveTenant.ID
	var jobID string
	jobStatus := "validated"
	if valid == 0 {
		jobStatus = "failed"
	}
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO import_jobs
				(tenant_id, import_type, file_name, status, total_rows, valid_rows, error_rows, column_mapping, created_by)
			VALUES ($1,'customers',$2,$3,$4,$5,$6,$7,$8) RETURNING id`,
			tenantID, header.Filename, jobStatus, len(rows), valid, failed, mappingJSON(mapping), p.User.ID).Scan(&jobID); err != nil {
			return err
		}
		for _, row := range rows {
			src, _ := json.Marshal(row.source)
			normalized, _ := json.Marshal(row.normalized)
			var errMsg *string
			if row.errMsg != "" {
				errMsg = &row.errMsg
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO import_job_rows
					(tenant_id, job_id, row_number, source_json, normalized_json, status, error_message)
				VALUES ($1,$2,$3,$4,$5,$6,$7)`,
				tenantID, jobID, row.rowNumber, src, normalized, row.status, errMsg); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "import.validated", EntityType: "import_job", EntityID: &jobID,
			After:         map[string]any{"valid": valid, "errors": failed},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	data, err := a.loadImportJob(r, p.ActiveTenant.ID, jobID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, data, nil)
}

func readImportRows(file interface{ Read([]byte) (int, error) }, filename string) ([][]string, error) {
	lower := strings.ToLower(filename)
	if strings.HasSuffix(lower, ".xlsx") || strings.HasSuffix(lower, ".xlsm") {
		book, err := excelize.OpenReader(file)
		if err != nil {
			return nil, err
		}
		defer book.Close()
		sheets := book.GetSheetList()
		if len(sheets) == 0 {
			return nil, fmt.Errorf("workbook has no sheets")
		}
		rows, err := book.GetRows(sheets[0])
		if err != nil {
			return nil, err
		}
		if len(rows) > 5001 {
			return nil, fmt.Errorf("workbook has too many rows")
		}
		return rows, nil
	}
	if strings.HasSuffix(lower, ".csv") || strings.HasSuffix(lower, ".txt") {
		reader := csv.NewReader(file)
		reader.FieldsPerRecord = -1
		return reader.ReadAll()
	}
	return nil, fmt.Errorf("unsupported file type")
}

func (a *API) loadImportJob(r *http.Request, tenantID, id string) (map[string]any, error) {
	var job importJob
	err := a.pool.QueryRow(r.Context(), `
		SELECT id, import_type, file_name, status, total_rows, valid_rows, error_rows, imported_rows,
		       column_mapping, rollback_status, rolled_back_at, rollback_message, created_at, completed_at
		FROM import_jobs WHERE tenant_id=$1 AND id=$2`, tenantID, id).
		Scan(&job.ID, &job.ImportType, &job.FileName, &job.Status, &job.TotalRows,
			&job.ValidRows, &job.ErrorRows, &job.ImportedRows, &job.ColumnMapping,
			&job.RollbackStatus, &job.RolledBackAt, &job.RollbackMessage, &job.CreatedAt, &job.CompletedAt)
	if err != nil {
		return nil, err
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT row_number, status, error_message, normalized_json
		FROM import_job_rows WHERE tenant_id=$1 AND job_id=$2 ORDER BY row_number`, tenantID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rowList := []map[string]any{}
	for rows.Next() {
		var rowNumber int
		var status string
		var errMsg *string
		var normalized []byte
		if err := rows.Scan(&rowNumber, &status, &errMsg, &normalized); err != nil {
			return nil, err
		}
		var data any
		_ = json.Unmarshal(normalized, &data)
		rowList = append(rowList, map[string]any{"row_number": rowNumber, "status": status,
			"error": errMsg, "data": data})
	}
	return map[string]any{"job": job, "rows": rowList}, nil
}

func (a *API) handleListImportJobs(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "data.import") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, import_type, file_name, status, total_rows, valid_rows, error_rows, imported_rows,
		       column_mapping, rollback_status, rolled_back_at, rollback_message, created_at, completed_at
		FROM import_jobs WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 50`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []importJob{}
	for rows.Next() {
		var job importJob
		if err := rows.Scan(&job.ID, &job.ImportType, &job.FileName, &job.Status, &job.TotalRows,
			&job.ValidRows, &job.ErrorRows, &job.ImportedRows, &job.ColumnMapping,
			&job.RollbackStatus, &job.RolledBackAt, &job.RollbackMessage, &job.CreatedAt, &job.CompletedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, job)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleGetImportJob(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "data.import") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	data, err := a.loadImportJob(r, p.ActiveTenant.ID, id)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, data, nil)
}

func (a *API) handleConfirmImport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "data.import") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var status, importType string
	if err := a.pool.QueryRow(r.Context(), `SELECT status, import_type FROM import_jobs WHERE tenant_id=$1 AND id=$2`,
		tenantID, id).Scan(&status, &importType); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if status != "validated" {
		a.fail(w, r, invalid("status", "INVALID_STATE", "Only validated imports can be confirmed."))
		return
	}
	if importType != "customers" {
		if _, _, err := a.confirmGenericImport(r, p, id, importType); err != nil {
			a.fail(w, r, err)
			return
		}
		data, err := a.loadImportJob(r, tenantID, id)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeData(w, http.StatusOK, data, nil)
		return
	}
	imported := 0
	failed := 0
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, normalized_json FROM import_job_rows
			WHERE tenant_id=$1 AND job_id=$2 AND status='valid' ORDER BY row_number`, tenantID, id)
		if err != nil {
			return err
		}
		type row struct {
			id   string
			data map[string]any
		}
		var list []row
		for rows.Next() {
			var rowID string
			var raw []byte
			if err := rows.Scan(&rowID, &raw); err != nil {
				rows.Close()
				return err
			}
			var data map[string]any
			_ = json.Unmarshal(raw, &data)
			list = append(list, row{id: rowID, data: data})
		}
		rows.Close()

		for _, item := range list {
			name, _ := item.data["name"].(string)
			code, _ := item.data["code"].(string)
			terms := 0
			if v, ok := item.data["payment_terms_days"].(float64); ok {
				terms = int(v)
			}
			if code == "" {
				generated, err := numbering.Next(r.Context(), tx, tenantID, "customer", "CUS-", 5)
				if err != nil {
					return err
				}
				code = generated
			}
			var customerID string
			err := tx.QueryRow(r.Context(), `
				INSERT INTO customers
					(tenant_id, code, name, customer_type, phone, email, gstin, status,
					 credit_limit, payment_terms_days, default_currency, notes, created_by, updated_by)
				VALUES ($1,$2,$3,'business',NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),'active',
				        NULLIF($7,'')::numeric, $8, $9, NULLIF($10,''), $11, $11)
				RETURNING id`,
				tenantID, code, name, item.data["phone"], item.data["email"], item.data["gstin"],
				item.data["credit_limit"], terms, p.ActiveTenant.Currency,
				item.data["notes"], p.User.ID).Scan(&customerID)
			if err != nil {
				if identity.IsUniqueViolation(err) {
					if _, err := tx.Exec(r.Context(), `
						UPDATE import_job_rows SET status='error', error_message='duplicate customer code'
						WHERE tenant_id=$1 AND id=$2`, tenantID, item.id); err != nil {
						return err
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
			if err := recordImportEntity(r, tx, tenantID, id, item.id, "customers", customerID); err != nil {
				return err
			}
			imported++
		}
		jobStatus := "completed"
		if imported == 0 {
			jobStatus = "failed"
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE import_jobs SET status=$3, imported_rows=$4, error_rows=error_rows+$5, completed_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, jobStatus, imported, failed); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "import.completed", EntityType: "import_job", EntityID: &id,
			After:         map[string]any{"imported": imported, "failed": failed},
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
	writeData(w, http.StatusOK, data, nil)
}

// ---------------------------------------------------------------------------
// CSV exports
// ---------------------------------------------------------------------------

var exportHeaders = map[string][]string{
	"customers":    {"code", "name", "phone", "email", "gstin", "status", "credit_limit", "payment_terms_days"},
	"orders":       {"order_number", "customer_name", "received_date", "promised_delivery_date", "status", "grand_total"},
	"invoices":     {"invoice_number", "customer_name", "invoice_date", "due_date", "status", "grand_total", "amount_paid"},
	"stock_ledger": {"transaction_number", "transaction_date", "transaction_type", "material_code", "material_name", "quantity", "value"},
}

func (a *API) handleCreateExport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "data.export") {
		return
	}
	var req struct {
		Dataset string `json:"dataset"`
		Format  string `json:"format"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Format == "" {
		req.Format = "csv"
	}
	if req.Format != "csv" && req.Format != "xlsx" {
		a.fail(w, r, invalid("format", "INVALID", "Format must be csv or xlsx."))
		return
	}
	headers, ok := exportHeaders[req.Dataset]
	if !ok {
		a.fail(w, r, invalid("dataset", "INVALID", "Unknown export dataset."))
		return
	}
	tenantID := p.ActiveTenant.ID
	rows, err := a.exportRows(r, tenantID, req.Dataset, headers)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	filename := fmt.Sprintf("%s-%s.%s", req.Dataset, time.Now().Format("20060102"), req.Format)
	var contentText string
	var contentBytes []byte
	mimeType := "text/csv"
	if req.Format == "xlsx" {
		book := excelize.NewFile()
		sheet := book.GetSheetName(0)
		for i, row := range rows {
			cell, _ := excelize.CoordinatesToCellName(1, i+1)
			values := make([]any, len(row))
			for j := range row {
				values[j] = row[j]
			}
			_ = book.SetSheetRow(sheet, cell, &values)
		}
		buf, err := book.WriteToBuffer()
		if err != nil {
			_ = book.Close()
			a.fail(w, r, err)
			return
		}
		_ = book.Close()
		contentBytes = buf.Bytes()
		mimeType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	} else {
		buf := &bytes.Buffer{}
		writer := csv.NewWriter(buf)
		for _, row := range rows {
			_ = writer.Write(row)
		}
		writer.Flush()
		if err := writer.Error(); err != nil {
			a.fail(w, r, err)
			return
		}
		contentText = buf.String()
	}
	var exportID string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO export_jobs (tenant_id, dataset, file_name, format, mime_type, status, row_count, content, content_bytea, created_by)
		VALUES ($1,$2,$3,$4,$5,'completed',$6,NULLIF($7,''),$8,$9) RETURNING id`,
		tenantID, req.Dataset, filename, req.Format, mimeType, len(rows)-1,
		contentText, contentBytes, p.User.ID).Scan(&exportID); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "data.exported", EntityType: "export_job", EntityID: &exportID,
		After:         map[string]any{"dataset": req.Dataset, "format": req.Format, "row_count": len(rows) - 1},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusCreated, map[string]any{
		"id": exportID, "dataset": req.Dataset, "format": req.Format, "file_name": filename,
		"row_count": len(rows) - 1, "download_url": "/api/v1/exports/" + exportID + "/download",
	}, nil)
}

func (a *API) exportRows(r *http.Request, tenantID, dataset string, headers []string) ([][]string, error) {
	var query string
	switch dataset {
	case "customers":
		query = `SELECT code, name, COALESCE(phone,''), COALESCE(email::text,''), COALESCE(gstin,''),
		                status, COALESCE(credit_limit::text,''), payment_terms_days::text
		         FROM customers WHERE tenant_id=$1 ORDER BY name`
	case "orders":
		query = `SELECT o.order_number, c.name, o.received_date::text, o.promised_delivery_date::text,
		                o.status, o.grand_total::text
		         FROM sales_orders o JOIN customers c ON c.tenant_id=o.tenant_id AND c.id=o.customer_id
		         WHERE o.tenant_id=$1 ORDER BY o.created_at DESC`
	case "invoices":
		query = `SELECT invoice_number, customer_name, invoice_date::text, due_date::text, status,
		                grand_total::text, amount_paid::text
		         FROM sales_invoices WHERE tenant_id=$1 ORDER BY created_at DESC`
	case "stock_ledger":
		query = `SELECT t.transaction_number, t.transaction_date::text, t.transaction_type, m.code, m.name,
		                l.quantity::text, l.value::text
		         FROM inventory_transaction_lines l
		         JOIN inventory_transactions t ON t.tenant_id=l.tenant_id AND t.id=l.transaction_id
		         JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		         WHERE l.tenant_id=$1 ORDER BY t.created_at DESC`
	default:
		return nil, invalid("dataset", "INVALID", "Unknown export dataset.")
	}
	rows, err := a.pool.Query(r.Context(), query, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := [][]string{headers}
	for rows.Next() {
		values := make([]string, len(headers))
		dest := make([]any, len(headers))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		out = append(out, values)
	}
	return out, rows.Err()
}

func (a *API) handleDownloadExport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "data.export") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var filename, content, mimeType string
	var contentBytes []byte
	if err := a.pool.QueryRow(r.Context(), `
		SELECT file_name, mime_type, COALESCE(content,''), content_bytea
		FROM export_jobs WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id).Scan(&filename, &mimeType, &content, &contentBytes); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, filename))
	if len(contentBytes) > 0 {
		_, _ = w.Write(contentBytes)
	} else {
		_, _ = w.Write([]byte(content))
	}
}

// parseImportMapping reads the optional guided column mapping from a multipart
// request. The JSON object maps canonical target fields to source column names.
func parseImportMapping(r *http.Request) (map[string]string, error) {
	raw := strings.TrimSpace(r.FormValue("mapping"))
	mapping := map[string]string{}
	if raw == "" {
		return mapping, nil
	}
	if err := json.Unmarshal([]byte(raw), &mapping); err != nil {
		return nil, invalid("mapping", "INVALID", "Column mapping must be a JSON object of target field to source column.")
	}
	if len(mapping) > 80 {
		return nil, invalid("mapping", "OUT_OF_RANGE", "Column mapping contains too many fields.")
	}
	clean := map[string]string{}
	for target, column := range mapping {
		target = strings.ToLower(strings.TrimSpace(target))
		column = strings.TrimSpace(column)
		if target == "" {
			continue
		}
		if column != "" {
			clean[target] = column
		}
	}
	return clean, nil
}

func mappingJSON(mapping map[string]string) string {
	data, _ := json.Marshal(mapping)
	return string(data)
}

func importRowSource(headers map[string]int, record []string, mapping map[string]string) map[string]string {
	source := map[string]string{}
	for key, idx := range headers {
		if idx < len(record) {
			source[key] = strings.TrimSpace(record[idx])
		}
	}
	for target, column := range mapping {
		idx, ok := headers[strings.ToLower(column)]
		if !ok || idx >= len(record) {
			continue
		}
		source[target] = strings.TrimSpace(record[idx])
	}
	return source
}

func recordImportEntity(r *http.Request, tx pgx.Tx, tenantID, jobID, rowID, entityType, entityID string) error {
	_, err := tx.Exec(r.Context(), `
		INSERT INTO import_job_entities (tenant_id, job_id, row_id, entity_type, entity_id)
		VALUES ($1,$2,$3,$4,$5)`, tenantID, jobID, rowID, entityType, entityID)
	return err
}
