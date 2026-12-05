package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/identity"
)

type reportColumn struct {
	Key   string
	Label string
	SQL   string
}

type reportSource struct {
	Table   string
	DateCol string
	Columns []reportColumn
	Numeric map[string]bool
}

var customReportSources = map[string]reportSource{
	"orders": {
		Table:   "sales_orders o JOIN customers c ON c.tenant_id=o.tenant_id AND c.id=o.customer_id",
		DateCol: "o.received_date",
		Columns: []reportColumn{
			{"order_number", "Order", "o.order_number"},
			{"customer", "Customer", "c.name"},
			{"received", "Received", "o.received_date::text"},
			{"status", "Status", "o.status"},
			{"priority", "Priority", "o.priority"},
			{"amount", "Amount", "o.grand_total::text"},
		},
		Numeric: map[string]bool{"amount": true},
	},
	"invoices": {
		Table:   "sales_invoices i JOIN customers c ON c.tenant_id=i.tenant_id AND c.id=i.customer_id",
		DateCol: "i.invoice_date",
		Columns: []reportColumn{
			{"invoice_number", "Invoice", "i.invoice_number"},
			{"customer", "Customer", "c.name"},
			{"invoice_date", "Invoice date", "i.invoice_date::text"},
			{"status", "Status", "i.status"},
			{"amount", "Invoice total", "i.grand_total::text"},
			{"paid", "Paid", "i.amount_paid::text"},
			{"outstanding", "Outstanding", "(i.grand_total + i.debit_total - i.credit_total - i.amount_paid)::text"},
		},
		Numeric: map[string]bool{"amount": true, "paid": true, "outstanding": true},
	},
	"customers": {
		Table: "customers c",
		Columns: []reportColumn{
			{"code", "Code", "c.code"},
			{"name", "Name", "c.name"},
			{"status", "Status", "c.status"},
			{"gstin", "GSTIN", "COALESCE(c.gstin,'')"},
			{"payment_terms_days", "Payment terms", "c.payment_terms_days::text"},
			{"credit_limit", "Credit limit", "COALESCE(c.credit_limit,0)::text"},
		},
		Numeric: map[string]bool{"payment_terms_days": true, "credit_limit": true},
	},
	"production": {
		Table:   "production_entries e",
		DateCol: "e.production_date",
		Columns: []reportColumn{
			{"entry_number", "Entry", "e.entry_number"},
			{"production_date", "Date", "e.production_date::text"},
			{"good", "Good", "e.good_quantity::text"},
			{"reject", "Reject", "e.reject_quantity::text"},
			{"rework", "Rework", "e.rework_quantity::text"},
			{"hours", "Hours", "e.hours_worked::text"},
		},
		Numeric: map[string]bool{"good": true, "reject": true, "rework": true, "hours": true},
	},
	"receipts": {
		Table:   "customer_receipts r JOIN customers c ON c.tenant_id=r.tenant_id AND c.id=r.customer_id",
		DateCol: "r.receipt_date",
		Columns: []reportColumn{
			{"receipt_number", "Receipt", "r.receipt_number"},
			{"customer", "Customer", "c.name"},
			{"receipt_date", "Date", "r.receipt_date::text"},
			{"amount", "Amount", "r.amount::text"},
			{"method", "Method", "r.method"},
		},
		Numeric: map[string]bool{"amount": true},
	},
}

type customReport struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Source      string    `json:"source"`
	Columns     []string  `json:"columns"`
	Aggregate   string    `json:"aggregate"`
	Metric      *string   `json:"metric,omitempty"`
	GroupBy     *string   `json:"group_by,omitempty"`
	IsShared    bool      `json:"is_shared"`
	CreatedAt   time.Time `json:"created_at"`
}

func columnMap(source reportSource) map[string]reportColumn {
	out := map[string]reportColumn{}
	for _, column := range source.Columns {
		out[column.Key] = column
	}
	return out
}

func validateCustomReport(sourceName string, columns []string, aggregate string, metric, groupBy *string) (reportSource, error) {
	source, ok := customReportSources[sourceName]
	if !ok {
		return source, invalid("source", "INVALID", "Unknown report source.")
	}
	if len(columns) == 0 || len(columns) > 12 {
		return source, invalid("columns", "OUT_OF_RANGE", "Choose between 1 and 12 columns.")
	}
	known := columnMap(source)
	for _, column := range columns {
		if _, ok := known[column]; !ok {
			return source, invalid("columns", "INVALID", "Unknown column "+column+".")
		}
	}
	switch aggregate {
	case "", "rows", "count", "sum", "avg":
	default:
		return source, invalid("aggregate", "INVALID", "Aggregate must be rows, count, sum or avg.")
	}
	if aggregate == "sum" || aggregate == "avg" {
		if metric == nil || !source.Numeric[*metric] {
			return source, invalid("metric", "INVALID", "Choose a numeric metric for this aggregate.")
		}
	}
	if groupBy != nil && *groupBy != "" {
		if _, ok := known[*groupBy]; !ok {
			return source, invalid("group_by", "INVALID", "Unknown group-by column.")
		}
	}
	return source, nil
}

func (a *API) handleListCustomReports(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, name, description, source, columns, aggregate, metric, group_by, is_shared, created_at
		FROM custom_reports
		WHERE tenant_id=$1 AND (created_by=$2 OR is_shared)
		ORDER BY is_shared, name`, p.ActiveTenant.ID, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []customReport{}
	for rows.Next() {
		var report customReport
		var raw []byte
		if err := rows.Scan(&report.ID, &report.Name, &report.Description, &report.Source, &raw,
			&report.Aggregate, &report.Metric, &report.GroupBy, &report.IsShared, &report.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		_ = json.Unmarshal(raw, &report.Columns)
		out = append(out, report)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateCustomReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.export") {
		return
	}
	var req struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Source      string   `json:"source"`
		Columns     []string `json:"columns"`
		Aggregate   string   `json:"aggregate"`
		Metric      *string  `json:"metric"`
		GroupBy     *string  `json:"group_by"`
		IsShared    bool     `json:"is_shared"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if len(req.Name) < 2 || len(req.Name) > 120 {
		a.fail(w, r, invalid("name", "OUT_OF_RANGE", "Report name must be between 2 and 120 characters."))
		return
	}
	if _, err := validateCustomReport(req.Source, req.Columns, req.Aggregate, req.Metric, req.GroupBy); err != nil {
		a.fail(w, r, err)
		return
	}
	columns, _ := json.Marshal(req.Columns)
	var id string
	err := a.pool.QueryRow(r.Context(), `
		INSERT INTO custom_reports
			(tenant_id, name, description, source, columns, aggregate, metric, group_by, is_shared, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (tenant_id, created_by, name)
		DO UPDATE SET description=EXCLUDED.description, source=EXCLUDED.source,
		              columns=EXCLUDED.columns, aggregate=EXCLUDED.aggregate, metric=EXCLUDED.metric,
		              group_by=EXCLUDED.group_by, is_shared=EXCLUDED.is_shared, updated_at=now()
		RETURNING id`,
		p.ActiveTenant.ID, req.Name, strings.TrimSpace(req.Description), req.Source, columns,
		req.Aggregate, req.Metric, req.GroupBy, req.IsShared, p.User.ID).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleDeleteCustomReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.export") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM custom_reports WHERE tenant_id=$1 AND id=$2 AND (created_by=$3 OR $4)`,
		p.ActiveTenant.ID, id, p.User.ID, p.Can("settings.manage"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) runCustomReport(w http.ResponseWriter, r *http.Request, tenantID, sourceName string,
	columns []string, aggregate string, metric, groupBy *string, from, to string) {
	source, err := validateCustomReport(sourceName, columns, aggregate, metric, groupBy)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	known := columnMap(source)
	args := []any{tenantID}
	// Build the select list and query explicitly to keep tenant/date scoping clear.
	where := ""
	if source.DateCol != "" {
		args = append(args, from, to)
		where = fmt.Sprintf("WHERE %s.tenant_id=$1 AND %s BETWEEN $2 AND $3",
			tenantAlias(source), source.DateCol)
	} else {
		where = fmt.Sprintf("WHERE %s.tenant_id=$1", tenantAlias(source))
	}
	selectCols := []string{}
	columnNames := []string{}
	columnKeys := []string{}
	groupKey := ""
	if groupBy != nil {
		groupKey = *groupBy
	}
	rowMode := aggregate == "" || aggregate == "rows"
	if rowMode {
		for _, key := range columns {
			column := known[key]
			selectCols = append(selectCols, column.SQL+" AS "+key)
			columnNames = append(columnNames, column.Label)
			columnKeys = append(columnKeys, key)
		}
	} else if groupKey != "" {
		column := known[groupKey]
		selectCols = append(selectCols, column.SQL+" AS group_key")
		columnNames = append(columnNames, column.Label)
		columnKeys = append(columnKeys, "group_key")
		valueExpr := "count(*)"
		if aggregate == "sum" || aggregate == "avg" {
			valueExpr = aggregate + "((" + known[*metric].SQL + ")::numeric)"
		}
		selectCols = append(selectCols, valueExpr+" AS value", "count(*) AS rows")
		columnNames = append(columnNames, strings.ToUpper(aggregate), "Rows")
		columnKeys = append(columnKeys, "value", "rows")
	} else {
		valueExpr := "count(*)"
		if aggregate == "sum" || aggregate == "avg" {
			valueExpr = aggregate + "((" + known[*metric].SQL + ")::numeric)"
		}
		selectCols = append(selectCols, valueExpr+" AS value")
		columnNames = append(columnNames, strings.ToUpper(aggregate))
		columnKeys = append(columnKeys, "value")
	}
	query := "SELECT " + strings.Join(selectCols, ", ") + " FROM " + source.Table + " " + where
	if !rowMode && groupKey != "" {
		query += " GROUP BY " + known[groupKey].SQL + " ORDER BY 2 DESC NULLS LAST LIMIT 200"
	} else if rowMode {
		order := "1"
		if source.DateCol != "" {
			order = known[columns[0]].SQL
		}
		query += " ORDER BY " + order + " DESC LIMIT 1000"
	}
	rows, err := a.pool.Query(r.Context(), query, args...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	fields := rows.FieldDescriptions()
	data := []map[string]any{}
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			a.fail(w, r, err)
			return
		}
		record := map[string]any{}
		for i, field := range fields {
			record[string(field.Name)] = values[i]
		}
		data = append(data, record)
	}
	writeData(w, http.StatusOK, map[string]any{
		"source": sourceName, "columns": columnNames, "keys": columnKeys, "rows": data,
		"from": from, "to": to, "aggregate": aggregate,
	}, nil)
}

func tenantAlias(source reportSource) string {
	if idx := strings.Index(source.Table, " "); idx > 0 {
		alias := strings.TrimSpace(source.Table[idx+1:])
		if idx2 := strings.Index(alias, " "); idx2 > 0 {
			alias = alias[:idx2]
		}
		if alias != "" {
			return alias
		}
	}
	return source.Table
}

func (a *API) handleRunCustomReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var report customReport
	var raw []byte
	if err := a.pool.QueryRow(r.Context(), `
		SELECT source, columns, aggregate, metric, group_by FROM custom_reports
		WHERE tenant_id=$1 AND id=$2 AND (created_by=$3 OR is_shared)`,
		p.ActiveTenant.ID, id, p.User.ID).Scan(&report.Source, &raw, &report.Aggregate,
		&report.Metric, &report.GroupBy); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	_ = json.Unmarshal(raw, &report.Columns)
	a.runCustomReport(w, r, p.ActiveTenant.ID, report.Source, report.Columns, report.Aggregate,
		report.Metric, report.GroupBy, rg.From, rg.To)
}

func (a *API) handlePreviewCustomReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req struct {
		Source    string   `json:"source"`
		Columns   []string `json:"columns"`
		Aggregate string   `json:"aggregate"`
		Metric    *string  `json:"metric"`
		GroupBy   *string  `json:"group_by"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Aggregate == "" {
		req.Aggregate = "rows"
	}
	a.runCustomReport(w, r, p.ActiveTenant.ID, req.Source, req.Columns, req.Aggregate,
		req.Metric, req.GroupBy, rg.From, rg.To)
}

var _ = pgx.ErrNoRows
