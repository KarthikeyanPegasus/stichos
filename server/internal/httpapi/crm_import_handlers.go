package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

var crmImportFields = []string{
	"company_name", "contact_name", "designation", "email", "phone", "whatsapp",
	"website", "city", "state", "country", "business_category", "company_size",
	"employee_count", "source", "source_url", "original_lead_score", "notes",
}

var crmImportAliases = map[string][]string{
	"company_name":        {"company name", "company", "organisation", "organization", "firm", "business name", "unit name", "prospect company", "company legal name"},
	"contact_name":        {"contact person", "contact name", "contact", "person name", "owner name", "proprietor name", "owner", "proprietor"},
	"designation":         {"designation", "role", "title", "position", "job title"},
	"email":               {"email", "email address", "e mail", "mail", "contact email", "email id"},
	"phone":               {"phone", "phone number", "mobile", "mobile number", "contact number", "telephone", "tel", "phone no"},
	"whatsapp":            {"whatsapp", "whatsapp number", "whatsapp no", "wa number"},
	"website":             {"website", "web site", "web", "company website", "url", "site"},
	"city":                {"city", "town", "location"},
	"state":               {"state", "region"},
	"country":             {"country"},
	"business_category":   {"business category", "category", "industry", "sector", "business type"},
	"company_size":        {"company size", "size"},
	"employee_count":      {"employee count", "employees", "number of employees", "no of employees", "no. of employees", "staff count", "staff"},
	"source":              {"source", "lead source", "source name"},
	"source_url":          {"source url", "source link", "listing url", "profile url", "reference url", "source website", "source page"},
	"original_lead_score": {"original lead score", "original score", "lead score", "score", "rating", "lead rating"},
	"notes":               {"notes", "note", "remarks", "remark", "comment", "comments", "description"},
}

func suggestCRMMapping(columns []string) map[string]string {
	mapping := map[string]string{}
	used := map[string]bool{}
	normalized := map[string]string{}
	for _, col := range columns {
		normalized[crm.NormalizeName(col)] = col
	}
	// Specific columns first so "source website" is not consumed as "website".
	order := []string{
		"source_url", "email", "phone", "whatsapp", "website", "designation",
		"contact_name", "company_name", "city", "state", "country",
		"business_category", "company_size", "employee_count", "source",
		"original_lead_score", "notes",
	}
	for _, field := range order {
		for _, alias := range crmImportAliases[field] {
			if col, ok := normalized[crm.NormalizeName(alias)]; ok && !used[col] {
				mapping[field] = col
				used[col] = true
				break
			}
		}
	}
	if _, ok := mapping["company_name"]; !ok {
		if col, ok := normalized["name"]; ok && !used[col] {
			mapping["company_name"] = col
			used[col] = true
		}
	} else if _, ok := mapping["contact_name"]; !ok {
		if col, ok := normalized["name"]; ok && !used[col] {
			mapping["contact_name"] = col
			used[col] = true
		}
	}
	return mapping
}

func (a *API) handleCRMCreateImport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		a.fail(w, r, invalid("file", "TOO_LARGE", "Upload an XLSX or CSV file up to 10 MB."))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		a.fail(w, r, invalid("file", "REQUIRED", "Select an XLSX or CSV file to upload."))
		return
	}
	defer file.Close()
	lower := strings.ToLower(header.Filename)
	if !strings.HasSuffix(lower, ".xlsx") && !strings.HasSuffix(lower, ".xlsm") && !strings.HasSuffix(lower, ".csv") {
		a.fail(w, r, invalid("file", "UNSUPPORTED_TYPE", "Only XLSX and CSV files are supported."))
		return
	}
	records, err := readImportRows(file, header.Filename)
	if err != nil {
		a.fail(w, r, invalid("file", "INVALID_FILE", "Could not read the uploaded file: "+err.Error()))
		return
	}
	if len(records) == 0 {
		a.fail(w, r, invalid("file", "EMPTY", "The file has no header row."))
		return
	}
	columns := make([]string, len(records[0]))
	for i, c := range records[0] {
		columns[i] = strings.TrimSpace(c)
	}
	for len(columns) > 0 && columns[len(columns)-1] == "" {
		columns = columns[:len(columns)-1]
	}
	if len(columns) == 0 {
		a.fail(w, r, invalid("file", "NO_COLUMNS", "The header row is empty."))
		return
	}
	type rawRow struct {
		rowNumber int
		source    map[string]string
	}
	var rows []rawRow
	for i, record := range records[1:] {
		empty := true
		for _, cell := range record {
			if strings.TrimSpace(cell) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		source := map[string]string{}
		for j, col := range columns {
			if j < len(record) {
				source[col] = strings.TrimSpace(record[j])
			} else {
				source[col] = ""
			}
		}
		rows = append(rows, rawRow{rowNumber: i + 2, source: source})
	}
	if len(rows) == 0 {
		a.fail(w, r, invalid("file", "EMPTY", "The file has a header but no data rows."))
		return
	}
	suggested := suggestCRMMapping(columns)
	mappingJSON, _ := json.Marshal(suggested)
	columnsJSON, _ := json.Marshal(columns)
	var importID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO crm_lead_imports
				(file_name, file_size, status, total_rows, columns, column_mapping, imported_by)
			VALUES ($1,$2,'uploaded',$3,$4,$5,$6) RETURNING id::text`,
			header.Filename, header.Size, len(rows), string(columnsJSON), string(mappingJSON), p.User.ID).Scan(&importID); err != nil {
			return err
		}
		for _, row := range rows {
			raw, _ := json.Marshal(row.source)
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO crm_lead_import_rows (import_id, row_number, source_json, status)
				VALUES ($1,$2,$3,'pending')`, importID, row.rowNumber, string(raw)); err != nil {
				return err
			}
		}
		return crmAudit(r.Context(), tx, p, "crm.import_uploaded", "crm_lead_import", importID, nil,
			map[string]any{"file_name": header.Filename, "total_rows": len(rows)}, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	// Automatically run validation with the suggested mapping for preview.
	if err := a.validateCRMImport(r.Context(), p, importID, suggested, ""); err != nil {
		a.fail(w, r, err)
		return
	}
	data, err := a.loadCRMImport(r.Context(), importID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, data, nil)
}

func (a *API) handleCRMUpdateImportMapping(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		ColumnMapping     map[string]string `json:"column_mapping"`
		DuplicateStrategy string            `json:"duplicate_strategy"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	importRow, err := queryOneMap(r.Context(), a.pool, `
		SELECT status, column_mapping FROM crm_lead_imports WHERE id=$1`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if importRow["status"] == "completed" || importRow["status"] == "cancelled" {
		writeError(w, r, http.StatusConflict, "IMPORT_CLOSED", "This import has already been completed or cancelled.")
		return
	}
	if req.ColumnMapping == nil {
		req.ColumnMapping = map[string]string{}
	}
	if err := a.validateCRMImport(r.Context(), p, id, req.ColumnMapping, req.DuplicateStrategy); err != nil {
		a.fail(w, r, err)
		return
	}
	data, err := a.loadCRMImport(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, data, nil)
}

func cleanImportString(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

func normalizeImportRow(source map[string]string, mapping map[string]string) (normalized map[string]any, errMsg string) {
	get := func(field string) string {
		col := mapping[field]
		if col == "" {
			return ""
		}
		return strings.TrimSpace(source[col])
	}
	normalized = map[string]any{
		"company_name":      truncateRunes(get("company_name"), 240),
		"contact_name":      truncateRunes(get("contact_name"), 200),
		"designation":       truncateRunes(get("designation"), 160),
		"email":             crm.NormalizeEmail(get("email")),
		"phone":             truncateRunes(get("phone"), 60),
		"whatsapp":          truncateRunes(get("whatsapp"), 60),
		"website":           strings.TrimSpace(get("website")),
		"city":              truncateRunes(get("city"), 120),
		"state":             truncateRunes(get("state"), 120),
		"country":           truncateRunes(get("country"), 120),
		"business_category": truncateRunes(get("business_category"), 160),
		"company_size":      truncateRunes(get("company_size"), 80),
		"source":            truncateRunes(get("source"), 160),
		"source_url":        strings.TrimSpace(get("source_url")),
		"notes":             get("notes"),
	}
	email := normalized["email"].(string)
	phone := normalized["phone"].(string)
	companyName := strings.TrimSpace(normalized["company_name"].(string))
	if companyName == "" {
		return normalized, "company_name is required"
	}
	if email != "" && !crm.ValidEmail(email) {
		return normalized, "email address is invalid"
	}
	if phone != "" && !crm.ValidPhone(phone) {
		return normalized, "phone number is invalid"
	}
	if raw := get("employee_count"); raw != "" {
		n, err := strconv.Atoi(strings.ReplaceAll(raw, ",", ""))
		if err != nil || n < 0 || n > 10000000 {
			return normalized, "employee_count is not a valid number"
		}
		normalized["employee_count"] = n
	} else {
		normalized["employee_count"] = nil
	}
	if raw := get("original_lead_score"); raw != "" {
		n, err := strconv.Atoi(strings.ReplaceAll(strings.TrimSpace(raw), ",", ""))
		if err != nil || n < 0 || n > 100 {
			return normalized, "original_lead_score must be a number between 0 and 100"
		}
		normalized["original_lead_score"] = n
	} else {
		normalized["original_lead_score"] = nil
	}
	if phone != "" {
		normalized["phone_normalized"] = crm.NormalizePhone(phone)
	} else {
		normalized["phone_normalized"] = ""
	}
	normalized["company_dedupe_key"] = crm.NormalizeCompanyKey(companyName, normalized["city"].(string))
	return normalized, ""
}

func (a *API) validateCRMImport(ctx context.Context, p identity.Principal, importID string, mapping map[string]string, duplicateStrategy string) error {
	im, err := queryOneMap(ctx, a.pool, `SELECT columns, duplicate_strategy FROM crm_lead_imports WHERE id=$1`, importID)
	if err != nil {
		return err
	}
	columns := []string{}
	if rawCols, ok := im["columns"].([]any); ok {
		for _, c := range rawCols {
			if s, ok := c.(string); ok {
				columns = append(columns, s)
			}
		}
	}
	columnSet := map[string]bool{}
	for _, c := range columns {
		columnSet[c] = true
	}
	cleanMapping := map[string]string{}
	for field, col := range mapping {
		if col == "" {
			continue
		}
		validField := false
		for _, f := range crmImportFields {
			if f == field {
				validField = true
				break
			}
		}
		if !validField {
			return invalid("column_mapping", "UNKNOWN_FIELD", "Unknown lead field "+field+".")
		}
		if !columnSet[col] {
			return invalid("column_mapping", "UNKNOWN_COLUMN", "Column "+col+" does not exist in the uploaded file.")
		}
		cleanMapping[field] = col
	}
	if cleanMapping["company_name"] == "" {
		return invalid("column_mapping", "MISSING_COLUMN", "Map a column to company_name before validating.")
	}
	if duplicateStrategy != "" && duplicateStrategy != "skip" && duplicateStrategy != "update" {
		return invalid("duplicate_strategy", "INVALID", "Duplicate strategy must be skip or update.")
	}
	if duplicateStrategy == "" {
		duplicateStrategy, _ = im["duplicate_strategy"].(string)
		if duplicateStrategy == "" {
			duplicateStrategy = "skip"
		}
	}
	rows, err := queryMaps(ctx, a.pool, `
		SELECT id::text AS id, row_number, source_json FROM crm_lead_import_rows
		WHERE import_id=$1 ORDER BY row_number`, importID)
	if err != nil {
		return err
	}
	tx, err := a.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	// Track duplicates already encountered inside this file.
	type seen struct {
		rowNumber int
		leadID    *string
		reason    string
		details   map[string]any
	}
	seenEmails := map[string]seen{}
	seenPhones := map[string]seen{}
	seenCompanies := map[string]seen{}
	counts := map[string]int{"valid": 0, "invalid": 0, "duplicate": 0}
	for _, row := range rows {
		rowID := row["id"].(string)
		rowNumber := asInt(row["row_number"])
		sourceRaw := map[string]string{}
		switch t := row["source_json"].(type) {
		case map[string]any:
			for k, v := range t {
				sourceRaw[k] = crm.StringValue(v)
			}
		default:
			raw, _ := json.Marshal(t)
			_ = json.Unmarshal(raw, &sourceRaw)
		}
		// Ensure source values are strings even if JSON decoded numbers/bools.
		for k, v := range sourceRaw {
			sourceRaw[k] = strings.TrimSpace(v)
		}
		normalized, errMsg := normalizeImportRow(sourceRaw, cleanMapping)
		normJSON, _ := json.Marshal(normalized)
		status := "valid"
		var dupReason *string
		var dupLeadID *string
		dupDetails := map[string]any{}
		if errMsg != "" {
			status = "invalid"
			counts["invalid"]++
		} else {
			email := normalized["email"].(string)
			phoneNorm := normalized["phone_normalized"].(string)
			companyKey := normalized["company_dedupe_key"].(string)
			companyCity := normalized["city"].(string)
			companyName := normalized["company_name"].(string)
			var dup *dupCandidate
			if email != "" {
				if prior, ok := seenEmails[email]; ok {
					dup = &dupCandidate{reason: "duplicate_in_file", details: map[string]any{"row_number": prior.rowNumber}}
					if prior.leadID != nil {
						dup.leadID = prior.leadID
					}
				} else if candidate, err := findDuplicateLeadTx(ctx, tx, email, phoneNorm, companyKey); err != nil {
					return err
				} else if candidate != nil {
					dup = candidate
				}
			}
			if dup == nil && phoneNorm != "" {
				if prior, ok := seenPhones[phoneNorm]; ok {
					dup = &dupCandidate{reason: "duplicate_in_file", details: map[string]any{"row_number": prior.rowNumber}}
					if prior.leadID != nil {
						dup.leadID = prior.leadID
					}
				} else if candidate, err := findDuplicateLeadTx(ctx, tx, "", phoneNorm, companyKey); err != nil {
					return err
				} else if candidate != nil {
					dup = candidate
				}
			}
			if dup == nil {
				if prior, ok := seenCompanies[companyKey]; ok {
					dup = &dupCandidate{reason: "duplicate_company_in_file", details: map[string]any{"row_number": prior.rowNumber}}
					if prior.leadID != nil {
						dup.leadID = prior.leadID
					}
				} else if candidate, err := findDuplicateLeadTx(ctx, tx, "", "", companyKey); err != nil {
					return err
				} else if candidate != nil {
					dup = candidate
				}
			}
			if dup != nil {
				status = "duplicate"
				counts["duplicate"]++
				reason := dup.reason
				dupReason = &reason
				dupLeadID = dup.leadID
				dupDetails = dup.details
				if dupDetails == nil {
					dupDetails = map[string]any{}
				}
				dupDetails["company_name"] = companyName
				dupDetails["city"] = companyCity
			} else {
				counts["valid"]++
				meta := seen{rowNumber: rowNumber}
				if email != "" {
					seenEmails[email] = meta
				}
				if phoneNorm != "" {
					seenPhones[phoneNorm] = meta
				}
				seenCompanies[companyKey] = meta
			}
		}
		var errPtr *string
		if errMsg != "" {
			errPtr = &errMsg
		}
		detailsJSON, _ := json.Marshal(dupDetails)
		if _, err := tx.Exec(ctx, `
			UPDATE crm_lead_import_rows
			SET normalized_json=$2, status=$3, error_message=$4, duplicate_reason=$5,
			    duplicate_of_lead_id=$6, duplicate_details=$7
			WHERE id=$1`,
			rowID, string(normJSON), status, errPtr, dupReason, dupLeadID, string(detailsJSON)); err != nil {
			return err
		}
	}
	mappingJSON, _ := json.Marshal(cleanMapping)
	if _, err := tx.Exec(ctx, `
		UPDATE crm_lead_imports
		SET status='validated', valid_rows=$2, invalid_rows=$3, duplicate_rows=$4,
		    skipped_rows=0, imported_rows=0, updated_rows=0, column_mapping=$5,
		    duplicate_strategy=$6
		WHERE id=$1`, importID, counts["valid"], counts["invalid"], counts["duplicate"], string(mappingJSON), duplicateStrategy); err != nil {
		return err
	}
	if err := crmAudit(ctx, tx, p, "crm.import_mapped", "crm_lead_import", importID, nil,
		map[string]any{"mapping": cleanMapping, "valid": counts["valid"], "invalid": counts["invalid"], "duplicate": counts["duplicate"]}, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type dupCandidate struct {
	leadID  *string
	reason  string
	details map[string]any
}

// findDuplicateLeadTx looks for an existing lead by email, normalized phone or
// company dedupe key. Empty arguments are skipped.
func findDuplicateLeadTx(ctx context.Context, q crmQuerier, email, phoneNorm, companyKey string) (*dupCandidate, error) {
	lookup := func(where string, arg string, reason string) (*dupCandidate, error) {
		var id, companyName, status string
		var existingEmail, existingPhone *string
		err := q.QueryRow(ctx, `
			SELECT l.id::text, c.name, l.status_code, l.email::text, l.phone
			FROM crm_leads l JOIN crm_companies c ON c.id=l.company_id
			WHERE l.merged_into_id IS NULL AND `+where+`
			ORDER BY l.created_at LIMIT 1`, arg).Scan(&id, &companyName, &status, &existingEmail, &existingPhone)
		if err != nil {
			if err == pgx.ErrNoRows {
				return nil, nil
			}
			return nil, err
		}
		details := map[string]any{
			"company_name": companyName, "status_code": status,
			"email": existingEmail, "phone": existingPhone,
		}
		return &dupCandidate{leadID: &id, reason: reason, details: details}, nil
	}
	if email != "" {
		if c, err := lookup("lower(l.email)=lower($1)", email, "email"); err != nil || c != nil {
			return c, err
		}
	}
	if phoneNorm != "" {
		if c, err := lookup("l.phone_normalized=$1", phoneNorm, "phone"); err != nil || c != nil {
			return c, err
		}
	}
	if companyKey != "" {
		if c, err := lookup("c.dedupe_key=$1", companyKey, "company"); err != nil || c != nil {
			return c, err
		}
	}
	return nil, nil
}

func (a *API) handleCRMImportDetail(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	data, err := a.loadCRMImport(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, data, nil)
}

func (a *API) handleCRMListImports(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT i.id::text AS id, i.file_name, i.file_size, i.status, i.total_rows, i.valid_rows,
		       i.invalid_rows, i.duplicate_rows, i.skipped_rows, i.imported_rows, i.updated_rows,
		       i.duplicate_strategy, i.imported_by::text AS imported_by, u.display_name AS imported_by_name,
		       i.created_at, i.completed_at
		FROM crm_lead_imports i LEFT JOIN users u ON u.id=i.imported_by
		ORDER BY i.created_at DESC LIMIT 100`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) loadCRMImport(ctx context.Context, id string) (map[string]any, error) {
	job, err := queryOneMap(ctx, a.pool, `
		SELECT i.id::text AS id, i.file_name, i.file_size, i.status, i.total_rows, i.valid_rows,
		       i.invalid_rows, i.duplicate_rows, i.skipped_rows, i.imported_rows, i.updated_rows,
		       i.columns, i.column_mapping, i.duplicate_strategy,
		       i.imported_by::text AS imported_by, u.display_name AS imported_by_name,
		       i.created_at, i.completed_at
		FROM crm_lead_imports i LEFT JOIN users u ON u.id=i.imported_by
		WHERE i.id=$1`, id)
	if err != nil {
		return nil, err
	}
	rows, err := queryMaps(ctx, a.pool, `
		SELECT r.id::text AS id, r.row_number, r.source_json, r.normalized_json, r.status,
		       r.error_message, r.duplicate_reason, r.duplicate_of_lead_id::text AS duplicate_of_lead_id,
		       r.duplicate_details, l.lead_number AS duplicate_lead_number
		FROM crm_lead_import_rows r
		LEFT JOIN crm_leads l ON l.id=r.duplicate_of_lead_id
		WHERE r.import_id=$1 ORDER BY r.row_number LIMIT 200`, id)
	if err != nil {
		return nil, err
	}
	totalRows := asInt(job["total_rows"])
	writeRows := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		source := row["source_json"]
		data := row["normalized_json"]
		if m, ok := data.(map[string]any); !ok || len(m) == 0 {
			data = source
		}
		writeRows = append(writeRows, map[string]any{
			"row_number": row["row_number"], "status": row["status"],
			"error": row["error_message"], "duplicate_reason": row["duplicate_reason"],
			"duplicate_of_lead_id":  row["duplicate_of_lead_id"],
			"duplicate_lead_number": row["duplicate_lead_number"],
			"duplicate_details":     row["duplicate_details"],
			"source":                source, "data": data,
		})
	}
	return map[string]any{
		"job": job, "columns": job["columns"], "suggested_mapping": job["column_mapping"],
		"rows": writeRows, "rows_truncated": totalRows > len(writeRows),
		"row_preview_limit": 200,
	}, nil
}

func (a *API) handleCRMConfirmImport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		DuplicateStrategy string `json:"duplicate_strategy"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var currentStatus, currentStrategy string
	if err := a.pool.QueryRow(r.Context(), `SELECT status, duplicate_strategy FROM crm_lead_imports WHERE id=$1`, id).
		Scan(&currentStatus, &currentStrategy); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if currentStatus == "completed" {
		writeError(w, r, http.StatusConflict, "IMPORT_COMPLETED", "This import has already been confirmed.")
		return
	}
	if currentStatus == "cancelled" {
		writeError(w, r, http.StatusConflict, "IMPORT_CANCELLED", "This import was cancelled.")
		return
	}
	if currentStatus != "validated" {
		writeError(w, r, http.StatusConflict, "IMPORT_NOT_VALIDATED", "Map and validate the import before confirming.")
		return
	}
	strategy := strings.TrimSpace(req.DuplicateStrategy)
	if strategy == "" {
		strategy = currentStrategy
	}
	if strategy != "skip" && strategy != "update" {
		a.fail(w, r, invalid("duplicate_strategy", "INVALID", "Duplicate strategy must be skip or update."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var fileName string
		var st string
		if err := tx.QueryRow(r.Context(), `SELECT file_name, status FROM crm_lead_imports WHERE id=$1 FOR UPDATE`, id).
			Scan(&fileName, &st); err != nil {
			return err
		}
		if st != "validated" {
			return invalid("import", "NOT_VALIDATED", "Import is no longer in a validated state.")
		}
		rows, err := queryMaps(r.Context(), tx, `
			SELECT id::text AS id, row_number, normalized_json, status, duplicate_of_lead_id::text AS duplicate_of_lead_id,
			       duplicate_reason, error_message
			FROM crm_lead_import_rows WHERE import_id=$1 ORDER BY row_number`, id)
		if err != nil {
			return err
		}
		var imported, updated, skipped, invalid int
		for _, row := range rows {
			rowID := row["id"].(string)
			rowStatus := row["status"].(string)
			if rowStatus == "invalid" || rowStatus == "skipped" {
				invalid++
				continue
			}
			if rowStatus != "valid" && rowStatus != "duplicate" {
				continue
			}
			normRaw, _ := json.Marshal(row["normalized_json"])
			norm := map[string]any{}
			_ = json.Unmarshal(normRaw, &norm)
			email := crm.StringValue(norm["email"])
			phoneNorm := crm.StringValue(norm["phone_normalized"])
			companyKey := crm.StringValue(norm["company_dedupe_key"])
			// Re-check duplicates inside the transaction in case another import
			// confirmed after this one was validated.
			var existingID *string
			reason := ""
			if rowStatus == "duplicate" {
				if s, ok := row["duplicate_of_lead_id"].(string); ok && s != "" {
					existingID = &s
				}
				reason, _ = row["duplicate_reason"].(string)
			}
			if existingID == nil {
				candidate, err := findDuplicateLeadTx(r.Context(), tx, email, phoneNorm, companyKey)
				if err != nil {
					return err
				}
				if candidate != nil {
					existingID = candidate.leadID
					reason = candidate.reason
				}
			}
			if existingID != nil {
				if strategy == "skip" {
					msg := fmt.Sprintf("Duplicate of existing lead (%s); skipped.", reason)
					if _, err := tx.Exec(r.Context(), `
						UPDATE crm_lead_import_rows SET status='skipped', error_message=$2, duplicate_of_lead_id=$3
						WHERE id=$1`, rowID, msg, *existingID); err != nil {
						return err
					}
					skipped++
				} else {
					if err := updateLeadFromImport(r.Context(), tx, p, *existingID, norm, fileName, id, asInt(row["row_number"])); err != nil {
						return err
					}
					if _, err := tx.Exec(r.Context(), `
						UPDATE crm_lead_import_rows SET status='updated', duplicate_of_lead_id=$2
						WHERE id=$1`, rowID, *existingID); err != nil {
						return err
					}
					updated++
				}
				continue
			}
			leadID, err := createLeadFromImport(r.Context(), tx, p, norm, fileName, id, asInt(row["row_number"]))
			if err != nil {
				return err
			}
			_ = leadID
			if _, err := tx.Exec(r.Context(), `UPDATE crm_lead_import_rows SET status='imported' WHERE id=$1`, rowID); err != nil {
				return err
			}
			imported++
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_lead_imports
			SET status='completed', duplicate_strategy=$2, imported_rows=$3, updated_rows=$4,
			    skipped_rows=$5, completed_at=now()
			WHERE id=$1`, id, strategy, imported, updated, skipped); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.import_confirmed", "crm_lead_import", id, nil,
			map[string]any{"imported": imported, "updated": updated, "skipped": skipped, "invalid": invalid,
				"duplicate_strategy": strategy, "file_name": fileName}, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	data, err := a.loadCRMImport(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, data, nil)
}

func (a *API) handleCRMCancelImport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE crm_lead_imports SET status='cancelled', completed_at=now()
		WHERE id=$1 AND status <> 'completed'`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, http.StatusConflict, "IMPORT_NOT_CANCELLABLE", "Import is missing or already completed.")
		return
	}
	_ = crmAudit(r.Context(), a.pool, p, "crm.import_cancelled", "crm_lead_import", id, nil, nil, "")
	writeData(w, http.StatusOK, map[string]any{"id": id, "status": "cancelled"}, nil)
}

func nullableString(v any) *string {
	s := strings.TrimSpace(crm.StringValue(v))
	if s == "" {
		return nil
	}
	return &s
}

func nullableInt(v any) *int {
	switch t := v.(type) {
	case *int:
		return t
	case *int64:
		if t == nil {
			return nil
		}
		n := int(*t)
		return &n
	case *float64:
		if t == nil {
			return nil
		}
		n := int(*t)
		return &n
	case float64:
		n := int(t)
		return &n
	case int:
		return &t
	case int32:
		n := int(t)
		return &n
	case int64:
		n := int(t)
		return &n
	case string:
		if strings.TrimSpace(t) == "" {
			return nil
		}
		n, err := strconv.Atoi(strings.TrimSpace(t))
		if err != nil {
			return nil
		}
		return &n
	}
	return nil
}

func upsertCompanyTx(ctx context.Context, tx pgx.Tx, norm map[string]any, overwrite bool) (string, error) {
	companyName := crm.StringValue(norm["company_name"])
	city := crm.StringValue(norm["city"])
	key := crm.NormalizeCompanyKey(companyName, city)
	var companyID string
	err := tx.QueryRow(ctx, `
		INSERT INTO crm_companies (name, dedupe_key, website, city, state, country, business_category, company_size, employee_count)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (dedupe_key) DO UPDATE SET
			name = CASE WHEN $10 THEN EXCLUDED.name ELSE crm_companies.name END,
			website = COALESCE(EXCLUDED.website, crm_companies.website),
			state = COALESCE(EXCLUDED.state, crm_companies.state),
			country = COALESCE(EXCLUDED.country, crm_companies.country),
			business_category = COALESCE(EXCLUDED.business_category, crm_companies.business_category),
			company_size = COALESCE(EXCLUDED.company_size, crm_companies.company_size),
			employee_count = COALESCE(EXCLUDED.employee_count, crm_companies.employee_count),
			updated_at = now()
		RETURNING id::text`,
		companyName, key, nullableString(norm["website"]), nullableString(city),
		nullableString(norm["state"]), nullableString(norm["country"]),
		nullableString(norm["business_category"]), nullableString(norm["company_size"]),
		nullableInt(norm["employee_count"]), overwrite).Scan(&companyID)
	return companyID, err
}

func insertPrimaryContactTx(ctx context.Context, tx pgx.Tx, companyID, leadID string, norm map[string]any) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO crm_contacts (company_id, lead_id, name, designation, email, phone, whatsapp, is_primary)
		VALUES ($1,$2,$3,$4,$5::citext,$6,$7,TRUE)`,
		companyID, leadID, nullableString(norm["contact_name"]), nullableString(norm["designation"]),
		nullableString(norm["email"]), nullableString(norm["phone"]), nullableString(norm["whatsapp"]))
	return err
}

func createLeadFromImport(ctx context.Context, tx pgx.Tx, p identity.Principal, norm map[string]any, fileName, importID string, rowNumber int) (string, error) {
	companyID, err := upsertCompanyTx(ctx, tx, norm, false)
	if err != nil {
		return "", err
	}
	leadNumber, err := nextLeadNumber(ctx, tx)
	if err != nil {
		return "", err
	}
	var phoneNorm *string
	if s := crm.StringValue(norm["phone_normalized"]); s != "" {
		phoneNorm = &s
	}
	var notes *string
	if s := crm.StringValue(norm["notes"]); s != "" {
		notes = &s
	}
	var leadID string
	err = tx.QueryRow(ctx, `
		INSERT INTO crm_leads
			(lead_number, company_id, contact_name, designation, email, phone, phone_normalized, whatsapp,
			 website, source, source_url, original_lead_score, notes, status_code, created_by)
		VALUES ($1,$2,$3,$4,$5::citext,$6,$7,$8,$9,$10,$11,$12,$13,'new',$14)
		RETURNING id::text`,
		leadNumber, companyID, nullableString(norm["contact_name"]), nullableString(norm["designation"]),
		nullableString(norm["email"]), nullableString(norm["phone"]), phoneNorm, nullableString(norm["whatsapp"]),
		nullableString(norm["website"]), nullableString(norm["source"]), nullableString(norm["source_url"]),
		nullableInt(norm["original_lead_score"]), notes, p.User.ID).Scan(&leadID)
	if err != nil {
		return "", err
	}
	if err := insertPrimaryContactTx(ctx, tx, companyID, leadID, norm); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO crm_lead_status_history (lead_id, from_status_code, to_status_code, changed_by, reason)
		VALUES ($1,NULL,'new',$2,$3)`, leadID, p.User.ID, "Imported from "+fileName); err != nil {
		return "", err
	}
	raw, _ := json.Marshal(map[string]any{"import_id": importID, "row_number": rowNumber, "file_name": fileName})
	if _, err := tx.Exec(ctx, `
		INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
		VALUES ($1,'import',$2,$3,$4,$5)`,
		leadID, "Lead imported", "Imported from "+fileName, string(raw), p.User.ID); err != nil {
		return "", err
	}
	if _, err := recalculateLeadScore(ctx, tx, leadID); err != nil {
		return "", err
	}
	return leadID, nil
}

func updateLeadFromImport(ctx context.Context, tx pgx.Tx, p identity.Principal, leadID string, norm map[string]any, fileName, importID string, rowNumber int) error {
	var companyID string
	var existingNotes *string
	if err := tx.QueryRow(ctx, `SELECT company_id::text, notes FROM crm_leads WHERE id=$1`, leadID).
		Scan(&companyID, &existingNotes); err != nil {
		return err
	}
	// Preserve existing notes and append new notes when they add information.
	mergedNotes := existingNotes
	if incoming := crm.StringValue(norm["notes"]); incoming != "" {
		if existingNotes == nil || strings.TrimSpace(*existingNotes) == "" {
			mergedNotes = &incoming
		} else if !strings.Contains(*existingNotes, incoming) {
			merged := *existingNotes + "\n\n[Re-import " + time.Now().Format("2006-01-02") + "] " + incoming
			mergedNotes = &merged
		}
	}
	var phoneNorm *string
	if s := crm.StringValue(norm["phone_normalized"]); s != "" {
		phoneNorm = &s
	}
	var email *string
	if s := crm.StringValue(norm["email"]); s != "" {
		// Do not overwrite with an email already owned by another lead.
		var otherExists bool
		_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM crm_leads WHERE lower(email)=lower($1) AND id<>$2 AND merged_into_id IS NULL)`, s, leadID).Scan(&otherExists)
		if !otherExists {
			email = &s
		}
	}
	var phone *string
	if s := crm.StringValue(norm["phone"]); s != "" {
		var otherExists bool
		if phoneNorm != nil {
			_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM crm_leads WHERE phone_normalized=$1 AND id<>$2 AND merged_into_id IS NULL)`, *phoneNorm, leadID).Scan(&otherExists)
		}
		if !otherExists {
			phone = &s
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE crm_leads SET
			contact_name = COALESCE($2, contact_name),
			designation = COALESCE($3, designation),
			email = COALESCE($4::citext, email),
			phone = COALESCE($5, phone),
			phone_normalized = COALESCE($6, phone_normalized),
			whatsapp = COALESCE($7, whatsapp),
			website = COALESCE($8, website),
			source = COALESCE($9, source),
			source_url = COALESCE($10, source_url),
			original_lead_score = COALESCE($11, original_lead_score),
			notes = $12,
			updated_at = now()
		WHERE id=$1`,
		leadID, nullableString(norm["contact_name"]), nullableString(norm["designation"]),
		email, phone, phoneNorm, nullableString(norm["whatsapp"]), nullableString(norm["website"]),
		nullableString(norm["source"]), nullableString(norm["source_url"]),
		nullableInt(norm["original_lead_score"]), mergedNotes); err != nil {
		return err
	}
	// Merge non-empty company fields into the existing company.
	if _, err := tx.Exec(ctx, `
		UPDATE crm_companies c SET
			website = COALESCE(NULLIF($2,''), c.website),
			state = COALESCE(NULLIF($3,''), c.state),
			country = COALESCE(NULLIF($4,''), c.country),
			business_category = COALESCE(NULLIF($5,''), c.business_category),
			company_size = COALESCE(NULLIF($6,''), c.company_size),
			employee_count = COALESCE($7, c.employee_count),
			updated_at = now()
		WHERE c.id=$1`,
		companyID, crm.StringValue(norm["website"]), crm.StringValue(norm["state"]),
		crm.StringValue(norm["country"]), crm.StringValue(norm["business_category"]),
		crm.StringValue(norm["company_size"]), nullableInt(norm["employee_count"])); err != nil {
		return err
	}
	// Update primary contact if one exists; otherwise insert one.
	tag, err := tx.Exec(ctx, `
		UPDATE crm_contacts SET
			name = COALESCE($2, name), designation = COALESCE($3, designation),
			email = COALESCE($4::citext, email), phone = COALESCE($5, phone),
			whatsapp = COALESCE($6, whatsapp), updated_at = now()
		WHERE lead_id=$1 AND is_primary`,
		leadID, nullableString(norm["contact_name"]), nullableString(norm["designation"]),
		nullableString(norm["email"]), nullableString(norm["phone"]), nullableString(norm["whatsapp"]))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		if err := insertPrimaryContactTx(ctx, tx, companyID, leadID, norm); err != nil {
			return err
		}
	}
	raw, _ := json.Marshal(map[string]any{"import_id": importID, "row_number": rowNumber, "file_name": fileName})
	if _, err := tx.Exec(ctx, `
		INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
		VALUES ($1,'import','Lead updated from re-import',$2,$3,$4)`,
		leadID, "Re-imported from "+fileName, string(raw), p.User.ID); err != nil {
		return err
	}
	_, err = recalculateLeadScore(ctx, tx, leadID)
	return err
}
