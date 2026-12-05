package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

type withholdingRule struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Section   string    `json:"section"`
	Name      string    `json:"name"`
	Rate      string    `json:"rate"`
	Threshold string    `json:"threshold"`
	Enabled   bool      `json:"enabled"`
	UpdatedAt time.Time `json:"updated_at"`
}

var defaultWithholdingRules = []struct{ kind, section, name, rate string }{
	{"tds", "194C", "Contractor payments", "1"},
	{"tds", "194J", "Professional fees", "10"},
	{"tds", "194H", "Commission or brokerage", "5"},
	{"tcs", "206C1H", "Sale of goods (TCS)", "0.1"},
}

func (a *API) ensureWithholdingRules(r *http.Request, tenantID string) error {
	for _, def := range defaultWithholdingRules {
		if _, err := a.pool.Exec(r.Context(), `
			INSERT INTO tax_withholding_rules (tenant_id, kind, section, name, rate)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (tenant_id, kind, section) DO NOTHING`,
			tenantID, def.kind, def.section, def.name, def.rate); err != nil {
			return err
		}
	}
	return nil
}

func (a *API) handleListWithholdingRules(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	if err := a.ensureWithholdingRules(r, p.ActiveTenant.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, kind, section, name, rate::text, threshold::text, enabled, updated_at
		FROM tax_withholding_rules WHERE tenant_id=$1 ORDER BY kind, section`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []withholdingRule{}
	for rows.Next() {
		var item withholdingRule
		if err := rows.Scan(&item.ID, &item.Kind, &item.Section, &item.Name, &item.Rate,
			&item.Threshold, &item.Enabled, &item.UpdatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleUpdateWithholdingRule(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Rate      *string `json:"rate"`
		Threshold *string `json:"threshold"`
		Enabled   *bool   `json:"enabled"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var rate, threshold *string
	if req.Rate != nil {
		d, err := parseDecimal(*req.Rate, "rate", decimal.Zero, decimal.NewFromInt(100), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		value := d.StringFixed(4)
		rate = &value
	}
	if req.Threshold != nil {
		d, err := parseDecimal(*req.Threshold, "threshold", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		value := d.StringFixed(4)
		threshold = &value
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE tax_withholding_rules
		SET rate=COALESCE($3::numeric, rate), threshold=COALESCE($4::numeric, threshold),
		    enabled=COALESCE($5, enabled), updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, rate, threshold, req.Enabled)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}

func (a *API) findWithholdingRule(r *http.Request, tenantID, kind, section string) (rate, threshold decimal.Decimal, ok bool) {
	if err := a.ensureWithholdingRules(r, tenantID); err != nil {
		return decimal.Zero, decimal.Zero, false
	}
	var rateRaw, thresholdRaw string
	err := a.pool.QueryRow(r.Context(), `
		SELECT rate::text, threshold::text FROM tax_withholding_rules
		WHERE tenant_id=$1 AND kind=$2 AND section=$3 AND enabled`,
		tenantID, kind, strings.ToUpper(section)).Scan(&rateRaw, &thresholdRaw)
	if err != nil {
		return decimal.Zero, decimal.Zero, false
	}
	return decimal.RequireFromString(rateRaw), decimal.RequireFromString(thresholdRaw), true
}

func (a *API) handleApplyInvoiceTCS(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.post") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Section string `json:"section"`
		Clear   bool   `json:"clear"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var status, subtotalRaw string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status, subtotal::text FROM sales_invoices WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id).Scan(&status, &subtotalRaw); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if status != "draft" {
		writeError(w, r, http.StatusConflict, "INVOICE_NOT_DRAFT", "TCS can only be applied to draft invoices.")
		return
	}
	section, rate, amount := "", decimal.Zero, decimal.Zero
	if !req.Clear {
		ruleRate, threshold, ok := a.findWithholdingRule(r, p.ActiveTenant.ID, "tcs", req.Section)
		if !ok {
			a.fail(w, r, invalid("section", "NOT_FOUND", "Select an enabled TCS section."))
			return
		}
		subtotal := decimal.RequireFromString(subtotalRaw)
		if subtotal.LessThan(threshold) {
			a.fail(w, r, invalid("section", "THRESHOLD", "Invoice value is below the TCS threshold for this section."))
			return
		}
		section, rate = strings.ToUpper(req.Section), ruleRate
		amount = subtotal.Mul(rate).Div(decimal.NewFromInt(100)).Round(2)
	}
	if _, err := a.pool.Exec(r.Context(), `
		UPDATE sales_invoices SET tcs_section=NULLIF($3,''), tcs_rate=$4, tcs_amount=$5
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, section, rate.StringFixed(4),
		amount.StringFixed(4)); err != nil {
		a.fail(w, r, err)
		return
	}
	inv, err := a.loadInvoice(r.Context(), p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, inv, nil)
}

func (a *API) handleApplyBillTDS(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.approve") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Section string `json:"section"`
		Clear   bool   `json:"clear"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var status, subtotalRaw string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status, subtotal::text FROM supplier_bills WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id).Scan(&status, &subtotalRaw); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if status != "draft" && status != "approved" {
		writeError(w, r, http.StatusConflict, "BILL_NOT_EDITABLE", "TDS can only be applied before the bill is paid.")
		return
	}
	section, rate, amount := "", decimal.Zero, decimal.Zero
	if !req.Clear {
		ruleRate, threshold, ok := a.findWithholdingRule(r, p.ActiveTenant.ID, "tds", req.Section)
		if !ok {
			a.fail(w, r, invalid("section", "NOT_FOUND", "Select an enabled TDS section."))
			return
		}
		subtotal := decimal.RequireFromString(subtotalRaw)
		if subtotal.LessThan(threshold) {
			a.fail(w, r, invalid("section", "THRESHOLD", "Bill value is below the TDS threshold for this section."))
			return
		}
		section, rate = strings.ToUpper(req.Section), ruleRate
		amount = subtotal.Mul(rate).Div(decimal.NewFromInt(100)).Round(2)
	}
	if _, err := a.pool.Exec(r.Context(), `
		UPDATE supplier_bills SET tds_section=NULLIF($3,''), tds_rate=$4, tds_amount=$5
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, section, rate.StringFixed(4),
		amount.StringFixed(4)); err != nil {
		a.fail(w, r, err)
		return
	}
	bill, err := scanSupplierBill(a.pool.QueryRow(r.Context(), supplierBillSelect+`
		WHERE b.tenant_id=$1 AND b.id=$2`, p.ActiveTenant.ID, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, bill, nil)
}

func (a *API) handleWithholdingReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	out := []map[string]any{}
	collect := func(kind, query string) {
		rows, err := a.pool.Query(r.Context(), query, tenantID, rg.From, rg.To)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var section string
			var count int
			var taxable, amount string
			if err := rows.Scan(&section, &count, &taxable, &amount); err != nil {
				continue
			}
			out = append(out, map[string]any{"kind": kind, "section": section, "count": count,
				"taxable_value": taxable, "amount": amount})
		}
	}
	collect("tcs", `SELECT tcs_section, count(*), COALESCE(sum(subtotal),0)::text,
		COALESCE(sum(tcs_amount),0)::text FROM sales_invoices
		WHERE tenant_id=$1 AND invoice_date BETWEEN $2 AND $3
		  AND tcs_section IS NOT NULL AND status NOT IN ('draft','void')
		GROUP BY tcs_section ORDER BY tcs_section`)
	collect("tds", `SELECT tds_section, count(*), COALESCE(sum(subtotal),0)::text,
		COALESCE(sum(tds_amount),0)::text FROM supplier_bills
		WHERE tenant_id=$1 AND bill_date BETWEEN $2 AND $3
		  AND tds_section IS NOT NULL AND status <> 'void'
		GROUP BY tds_section ORDER BY tds_section`)
	writeData(w, http.StatusOK, map[string]any{"from": rg.From, "to": rg.To, "rows": out}, nil)
}
