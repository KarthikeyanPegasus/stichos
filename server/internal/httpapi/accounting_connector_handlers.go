package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/integrations"
)

func (a *API) handleListAccountingMappings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	provider := strings.ToLower(r.PathValue("provider"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT local_account, external_account_id, external_name, updated_at
		FROM accounting_account_mappings WHERE tenant_id=$1 AND provider=$2
		ORDER BY local_account`, p.ActiveTenant.ID, provider)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var local, external, name string
		var updated time.Time
		if err := rows.Scan(&local, &external, &name, &updated); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"local_account": local, "external_account_id": external,
			"external_name": name, "updated_at": updated})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleSaveAccountingMappings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	provider := strings.ToLower(r.PathValue("provider"))
	if provider != "zoho_books" && provider != "quickbooks" {
		a.fail(w, r, invalid("provider", "INVALID", "Accounting provider must be zoho_books or quickbooks."))
		return
	}
	var req struct {
		Mappings []struct {
			LocalAccount      string `json:"local_account"`
			ExternalAccountID string `json:"external_account_id"`
			ExternalName      string `json:"external_name"`
		} `json:"mappings"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Mappings) == 0 || len(req.Mappings) > 200 {
		a.fail(w, r, invalid("mappings", "OUT_OF_RANGE", "Provide between 1 and 200 account mappings."))
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		for _, mapping := range req.Mappings {
			local := strings.TrimSpace(mapping.LocalAccount)
			external := strings.TrimSpace(mapping.ExternalAccountID)
			if local == "" || external == "" {
				return invalid("mappings", "INVALID", "Each mapping needs a local account and external account ID.")
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO accounting_account_mappings
					(tenant_id, provider, local_account, external_account_id, external_name)
				VALUES ($1,$2,$3,$4,$5)
				ON CONFLICT (tenant_id, provider, local_account)
				DO UPDATE SET external_account_id=EXCLUDED.external_account_id,
				    external_name=EXCLUDED.external_name, updated_at=now()`,
				tenantID, provider, local, external, strings.TrimSpace(mapping.ExternalName)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"provider": provider, "saved": len(req.Mappings)}, nil)
}

func (a *API) handleListAccountingRuns(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	provider := strings.ToLower(r.PathValue("provider"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, period_from::text, period_to::text, status, pushed, failed,
		       COALESCE(error_message,''), created_at, finished_at
		FROM accounting_connector_runs WHERE tenant_id=$1 AND provider=$2
		ORDER BY created_at DESC LIMIT 25`, p.ActiveTenant.ID, provider)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, from, to, status, message string
		var pushed, failed int
		var createdAt time.Time
		var finishedAt *time.Time
		if err := rows.Scan(&id, &from, &to, &status, &pushed, &failed, &message, &createdAt, &finishedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "period_from": from, "period_to": to,
			"status": status, "pushed": pushed, "failed": failed, "error_message": message,
			"created_at": createdAt, "finished_at": finishedAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

type journalVoucher struct {
	Key       string
	Date      string
	Type      string
	Number    string
	Party     string
	Narration string
	Lines     []integrations.JournalLine
}

func groupLedgerVouchers(rows []ledgerRow) []journalVoucher {
	type accountTotal struct {
		account       string
		debit, credit decimal.Decimal
		note          string
	}
	order := []string{}
	vouchers := map[string]*journalVoucher{}
	accounts := map[string]map[string]*accountTotal{}
	for _, row := range rows {
		key := row.Type + ":" + row.Number + ":" + row.Date
		voucher := vouchers[key]
		if voucher == nil {
			voucher = &journalVoucher{Key: key, Date: row.Date, Type: row.Type,
				Number: row.Number, Party: row.Party, Narration: row.Type + " " + row.Number}
			vouchers[key] = voucher
			order = append(order, key)
			accounts[key] = map[string]*accountTotal{}
		}
		total := accounts[key][row.Account]
		if total == nil {
			total = &accountTotal{account: row.Account}
			accounts[key][row.Account] = total
		}
		total.debit = total.debit.Add(row.Debit)
		total.credit = total.credit.Add(row.Credit)
		if total.note == "" {
			total.note = row.Narration
		}
	}
	for _, key := range order {
		voucher := vouchers[key]
		for _, total := range accounts[key] {
			if total.debit.GreaterThan(decimal.Zero) {
				voucher.Lines = append(voucher.Lines, integrations.JournalLine{
					Account: total.account, Amount: total.debit.StringFixed(2), Debit: true, Note: total.note})
			}
			if total.credit.GreaterThan(decimal.Zero) {
				voucher.Lines = append(voucher.Lines, integrations.JournalLine{
					Account: total.account, Amount: total.credit.StringFixed(2), Debit: false, Note: total.note})
			}
		}
	}
	return voucherList(vouchers, order)
}

func voucherList(vouchers map[string]*journalVoucher, order []string) []journalVoucher {
	out := make([]journalVoucher, 0, len(order))
	for _, key := range order {
		if len(vouchers[key].Lines) > 0 {
			out = append(out, *vouchers[key])
		}
	}
	return out
}

func (a *API) handlePushAccountingExport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.export") {
		return
	}
	var req struct {
		Provider string `json:"provider"`
		From     string `json:"from"`
		To       string `json:"to"`
		DryRun   bool   `json:"dry_run"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Provider = strings.ToLower(strings.TrimSpace(req.Provider))
	if req.Provider != "zoho_books" && req.Provider != "quickbooks" {
		a.fail(w, r, invalid("provider", "INVALID", "Provider must be zoho_books or quickbooks."))
		return
	}
	from, err := parseDate(req.From, "from")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	to, err := parseDate(req.To, "to")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if to.Before(from) || to.Sub(from) > 366*24*time.Hour {
		a.fail(w, r, invalid("to", "OUT_OF_RANGE", "Range must be at most 366 days."))
		return
	}
	tenantID := p.ActiveTenant.ID
	ledger := a.buildLedgerRows(r.Context(), tenantID, from.Format("2006-01-02"), to.Format("2006-01-02"))
	vouchers := groupLedgerVouchers(ledger)

	config, enabled, err := a.integrationConfig(r.Context(), tenantID, "accounting", req.Provider)
	if err != nil || !enabled {
		a.fail(w, r, invalid("integration", "NOT_CONFIGURED", "Enable this accounting integration first."))
		return
	}

	mappings := map[string]string{}
	mappingRows, err := a.pool.Query(r.Context(), `
		SELECT local_account, external_account_id FROM accounting_account_mappings
		WHERE tenant_id=$1 AND provider=$2`, tenantID, req.Provider)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for mappingRows.Next() {
		var local, external string
		if err := mappingRows.Scan(&local, &external); err != nil {
			mappingRows.Close()
			a.fail(w, r, err)
			return
		}
		mappings[local] = external
	}
	mappingRows.Close()

	missingSet := map[string]bool{}
	for _, voucher := range vouchers {
		for _, line := range voucher.Lines {
			if mappings[line.Account] == "" {
				missingSet[line.Account] = true
			}
		}
	}
	missing := []string{}
	for account := range missingSet {
		missing = append(missing, account)
	}
	if req.DryRun {
		writeData(w, http.StatusOK, map[string]any{
			"provider": req.Provider, "vouchers": len(vouchers),
			"unmapped_accounts": missing, "ready": len(missing) == 0,
		}, nil)
		return
	}
	if len(missing) > 0 {
		writeError(w, r, http.StatusUnprocessableEntity, "ACCOUNT_MAPPING_REQUIRED",
			"Map these accounts before pushing: "+strings.Join(missing, ", "))
		return
	}

	pushedKeys := map[string]bool{}
	keyRows, err := a.pool.Query(r.Context(), `
		SELECT voucher_key FROM accounting_pushed_vouchers WHERE tenant_id=$1 AND provider=$2`,
		tenantID, req.Provider)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for keyRows.Next() {
		var key string
		if err := keyRows.Scan(&key); err != nil {
			keyRows.Close()
			a.fail(w, r, err)
			return
		}
		pushedKeys[key] = true
	}
	keyRows.Close()

	var runID string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO accounting_connector_runs (tenant_id, provider, period_from, period_to, created_by)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		tenantID, req.Provider, from.Format("2006-01-02"), to.Format("2006-01-02"), p.User.ID).Scan(&runID); err != nil {
		a.fail(w, r, err)
		return
	}

	pushed, failed, skipped := 0, 0, 0
	errorsList := []string{}
	for _, voucher := range vouchers {
		if pushedKeys[voucher.Key] {
			skipped++
			continue
		}
		lines := make([]integrations.JournalLine, 0, len(voucher.Lines))
		for _, line := range voucher.Lines {
			line.Account = mappings[line.Account]
			lines = append(lines, line)
		}
		entry := integrations.JournalEntry{Date: voucher.Date, Reference: voucher.Number,
			Narration: voucher.Narration, Party: voucher.Party, Lines: lines}
		if req.Provider == "zoho_books" {
			err = integrations.PushZohoJournal(r.Context(), config, entry)
		} else {
			err = integrations.PushQuickBooksJournal(r.Context(), config, entry)
		}
		if err != nil {
			failed++
			if len(errorsList) < 10 {
				errorsList = append(errorsList, voucher.Number+": "+err.Error())
			}
			continue
		}
		pushed++
		_, _ = a.pool.Exec(r.Context(), `
			INSERT INTO accounting_pushed_vouchers (tenant_id, provider, voucher_key, run_id)
			VALUES ($1,$2,$3,$4)
			ON CONFLICT (tenant_id, provider, voucher_key) DO NOTHING`,
			tenantID, req.Provider, voucher.Key, runID)
	}

	status := "completed"
	var errorMessage any
	if failed > 0 {
		status = "failed"
		errorMessage = strings.Join(errorsList, "; ")
	}
	_, _ = a.pool.Exec(r.Context(), `
		UPDATE accounting_connector_runs
		SET status=$3, pushed=$4, failed=$5, error_message=$6, finished_at=now()
		WHERE tenant_id=$1 AND id=$2`, tenantID, runID, status, pushed, failed, errorMessage)
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "accounting.connector_pushed", EntityType: "accounting_run", EntityID: &runID,
		After: map[string]any{"provider": req.Provider, "pushed": pushed, "failed": failed,
			"skipped": skipped, "from": from.Format("2006-01-02"), "to": to.Format("2006-01-02")},
		CorrelationID: correlationID(r.Context()),
	})
	description := fmt.Sprintf("pushed %d, failed %d, skipped %d", pushed, failed, skipped)
	a.markIntegrationCheck(r.Context(), tenantID, "accounting", req.Provider, description)
	writeData(w, http.StatusOK, map[string]any{
		"run_id": runID, "provider": req.Provider, "pushed": pushed, "failed": failed,
		"skipped": skipped, "errors": errorsList,
	}, nil)
}

var _ = context.Background
