package httpapi

import (
	"encoding/csv"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

type bankStatementLine struct {
	ID          string    `json:"id"`
	TxnDate     string    `json:"txn_date"`
	Description string    `json:"description"`
	Reference   *string   `json:"reference,omitempty"`
	Debit       string    `json:"debit"`
	Credit      string    `json:"credit"`
	Balance     *string   `json:"balance,omitempty"`
	Status      string    `json:"status"`
	MatchedType *string   `json:"matched_type,omitempty"`
	MatchedID   *string   `json:"matched_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type bankStatement struct {
	ID             string    `json:"id"`
	AccountName    string    `json:"account_name"`
	StatementFrom  *string   `json:"statement_from,omitempty"`
	StatementTo    *string   `json:"statement_to,omitempty"`
	FileName       *string   `json:"file_name,omitempty"`
	LineCount      int       `json:"line_count"`
	MatchedCount   int       `json:"matched_count"`
	UnmatchedCount int       `json:"unmatched_count"`
	CreatedAt      time.Time `json:"created_at"`
}

func (a *API) handleListBankStatements(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT s.id, s.account_name, s.statement_from::text, s.statement_to::text, s.file_name,
		       s.line_count,
		       (SELECT count(*) FROM bank_statement_lines l WHERE l.tenant_id=s.tenant_id
		        AND l.statement_id=s.id AND l.status='matched'),
		       (SELECT count(*) FROM bank_statement_lines l WHERE l.tenant_id=s.tenant_id
		        AND l.statement_id=s.id AND l.status='unmatched'),
		       s.created_at
		FROM bank_statements s WHERE s.tenant_id=$1 ORDER BY s.created_at DESC LIMIT 50`,
		p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []bankStatement{}
	for rows.Next() {
		var item bankStatement
		if err := rows.Scan(&item.ID, &item.AccountName, &item.StatementFrom, &item.StatementTo,
			&item.FileName, &item.LineCount, &item.MatchedCount, &item.UnmatchedCount, &item.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func parseStatementDate(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	for _, layout := range []string{"2006-01-02", "02/01/2006", "02-01-2006", "2006/01/02"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, invalid("date", "INVALID", "Statement dates must be YYYY-MM-DD or DD/MM/YYYY.")
}

func (a *API) handleImportBankStatement(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.post") {
		return
	}
	var req struct {
		AccountName   string `json:"account_name"`
		StatementFrom string `json:"statement_from"`
		StatementTo   string `json:"statement_to"`
		FileName      string `json:"file_name"`
		CSV           string `json:"csv"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.AccountName = strings.TrimSpace(req.AccountName)
	if req.AccountName == "" || strings.TrimSpace(req.CSV) == "" {
		a.fail(w, r, invalid("csv", "REQUIRED", "Account name and CSV content are required."))
		return
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(req.CSV, "\ufeff")))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		a.fail(w, r, invalid("csv", "INVALID", "CSV could not be parsed: "+err.Error()))
		return
	}
	type parsedLine struct {
		date                   time.Time
		description            string
		reference              string
		debit, credit, balance decimal.Decimal
		hasBalance             bool
	}
	lines := []parsedLine{}
	for i, record := range records {
		if len(record) < 2 {
			continue
		}
		if i == 0 {
			if _, err := parseStatementDate(record[0]); err != nil {
				continue // header row
			}
		}
		if strings.TrimSpace(record[0]) == "" {
			continue
		}
		date, err := parseStatementDate(record[0])
		if err != nil {
			a.fail(w, r, err)
			return
		}
		get := func(index int) string {
			if index < len(record) {
				return strings.TrimSpace(record[index])
			}
			return ""
		}
		debit, err := decimal.NewFromString(defaultZero(get(3)))
		if err != nil {
			a.fail(w, r, invalid("debit", "INVALID", "Row "+get(0)+": invalid debit."))
			return
		}
		credit, err := decimal.NewFromString(defaultZero(get(4)))
		if err != nil {
			a.fail(w, r, invalid("credit", "INVALID", "Row "+get(0)+": invalid credit."))
			return
		}
		line := parsedLine{date: date, description: get(1), reference: get(2), debit: debit, credit: credit}
		if rawBalance := get(5); rawBalance != "" {
			if value, err := decimal.NewFromString(rawBalance); err == nil {
				line.balance = value
				line.hasBalance = true
			}
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 || len(lines) > 5000 {
		a.fail(w, r, invalid("csv", "OUT_OF_RANGE", "Import between 1 and 5000 statement rows."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var statementID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var from, to any
		if req.StatementFrom != "" {
			parsed, err := parseDate(req.StatementFrom, "statement_from")
			if err != nil {
				return err
			}
			from = parsed
		}
		if req.StatementTo != "" {
			parsed, err := parseDate(req.StatementTo, "statement_to")
			if err != nil {
				return err
			}
			to = parsed
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO bank_statements
				(tenant_id, account_name, statement_from, statement_to, file_name, line_count, created_by)
			VALUES ($1,$2,$3,$4,NULLIF($5,''),$6,$7) RETURNING id`,
			tenantID, req.AccountName, from, to, req.FileName, len(lines), p.User.ID).Scan(&statementID); err != nil {
			return err
		}
		for _, line := range lines {
			var balance any
			if line.hasBalance {
				balance = line.balance.String()
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO bank_statement_lines
					(tenant_id, statement_id, txn_date, description, reference, debit, credit, balance)
				VALUES ($1,$2,$3,$4,NULLIF($5,''),$6,$7,$8)`,
				tenantID, statementID, line.date, line.description, line.reference,
				line.debit.String(), line.credit.String(), balance); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "bank_statement.imported", EntityType: "bank_statement", EntityID: &statementID,
			After:         map[string]any{"account": req.AccountName, "lines": len(lines)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": statementID, "line_count": len(lines)}, nil)
}

func defaultZero(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return "0"
	}
	return raw
}

func (a *API) handleGetBankStatement(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, txn_date::text, description, reference, debit::text, credit::text, balance::text,
		       status, matched_type, matched_id::text, created_at
		FROM bank_statement_lines WHERE tenant_id=$1 AND statement_id=$2 ORDER BY txn_date, created_at`,
		p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []bankStatementLine{}
	for rows.Next() {
		var line bankStatementLine
		if err := rows.Scan(&line.ID, &line.TxnDate, &line.Description, &line.Reference,
			&line.Debit, &line.Credit, &line.Balance, &line.Status, &line.MatchedType,
			&line.MatchedID, &line.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, line)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleIgnoreBankLine(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.post") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE bank_statement_lines SET status='ignored' WHERE tenant_id=$1 AND id=$2 AND status='unmatched'`,
		p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, http.StatusConflict, "LINE_NOT_UNMATCHED", "Only unmatched lines can be ignored.")
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "ignored"}, nil)
}

func (a *API) handleAutoMatchBankStatement(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.post") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	matched := 0
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, txn_date::text, credit::text, debit::text FROM bank_statement_lines
			WHERE tenant_id=$1 AND statement_id=$2 AND status='unmatched' FOR UPDATE`, tenantID, id)
		if err != nil {
			return err
		}
		type line struct{ id, date, credit, debit string }
		lines := []line{}
		for rows.Next() {
			var item line
			if err := rows.Scan(&item.id, &item.date, &item.credit, &item.debit); err != nil {
				rows.Close()
				return err
			}
			lines = append(lines, item)
		}
		rows.Close()
		for _, item := range lines {
			credit := decimal.RequireFromString(item.credit)
			debit := decimal.RequireFromString(item.debit)
			if credit.GreaterThan(decimal.Zero) {
				var receiptID string
				err := tx.QueryRow(r.Context(), `
					SELECT id FROM customer_receipts
					WHERE tenant_id=$1 AND status='posted' AND amount=$2
					  AND receipt_date BETWEEN $3::date - 7 AND $3::date + 7
					  AND NOT EXISTS (SELECT 1 FROM bank_statement_lines l
					                  WHERE l.tenant_id=$1 AND l.matched_type='customer_receipt' AND l.matched_id=customer_receipts.id)
					ORDER BY abs(receipt_date - $3::date) LIMIT 1`,
					tenantID, credit.String(), item.date).Scan(&receiptID)
				if err == nil {
					if _, err := tx.Exec(r.Context(), `
						UPDATE bank_statement_lines SET status='matched', matched_type='customer_receipt',
						       matched_id=$3, matched_at=now(), matched_by=$4
						WHERE tenant_id=$1 AND id=$2`, tenantID, item.id, receiptID, p.User.ID); err != nil {
						return err
					}
					matched++
				}
			}
			if debit.GreaterThan(decimal.Zero) {
				var expenseID string
				err := tx.QueryRow(r.Context(), `
					SELECT id FROM expenses
					WHERE tenant_id=$1 AND status IN ('approved','posted') AND amount=$2
					  AND expense_date BETWEEN $3::date - 7 AND $3::date + 7
					  AND NOT EXISTS (SELECT 1 FROM bank_statement_lines l
					                  WHERE l.tenant_id=$1 AND l.matched_type='expense' AND l.matched_id=expenses.id)
					ORDER BY abs(expense_date - $3::date) LIMIT 1`,
					tenantID, debit.String(), item.date).Scan(&expenseID)
				if err == nil {
					if _, err := tx.Exec(r.Context(), `
						UPDATE bank_statement_lines SET status='matched', matched_type='expense',
						       matched_id=$3, matched_at=now(), matched_by=$4
						WHERE tenant_id=$1 AND id=$2`, tenantID, item.id, expenseID, p.User.ID); err != nil {
						return err
					}
					matched++
				}
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "bank_statement.auto_matched", EntityType: "bank_statement", EntityID: &id,
			After:         map[string]any{"matched": matched},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]int{"matched": matched}, nil)
}
