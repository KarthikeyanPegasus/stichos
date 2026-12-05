package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListExchangeRates(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, quote_currency, rate::text, effective_date::text, source, created_at
		FROM exchange_rates WHERE tenant_id=$1 ORDER BY quote_currency, effective_date DESC LIMIT 200`,
		p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, quote, rate, effective, source string
		var createdAt time.Time
		if err := rows.Scan(&id, &quote, &rate, &effective, &source, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "quote_currency": quote, "rate": rate,
			"effective_date": effective, "source": source, "created_at": createdAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleUpsertExchangeRate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		QuoteCurrency string `json:"quote_currency"`
		Rate          string `json:"rate"`
		EffectiveDate string `json:"effective_date"`
		Source        string `json:"source"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.QuoteCurrency = strings.ToUpper(strings.TrimSpace(req.QuoteCurrency))
	if len(req.QuoteCurrency) != 3 {
		a.fail(w, r, invalid("quote_currency", "INVALID", "Quote currency must be a three-letter code."))
		return
	}
	rate, err := parseDecimal(req.Rate, "rate", decimal.Zero, decimal.NewFromInt(1_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	effective := time.Now()
	if strings.TrimSpace(req.EffectiveDate) != "" {
		parsed, err := parseDate(req.EffectiveDate, "effective_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		effective = parsed
	}
	if req.Source == "" {
		req.Source = "manual"
	}
	var id string
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO exchange_rates (tenant_id, quote_currency, rate, effective_date, source, created_by)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (tenant_id, quote_currency, effective_date)
		DO UPDATE SET rate=EXCLUDED.rate, source=EXCLUDED.source
		RETURNING id`,
		p.ActiveTenant.ID, req.QuoteCurrency, rate.StringFixed(6), effective, req.Source, p.User.ID).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleDeleteExchangeRate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM exchange_rates WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id)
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

func (a *API) handleFXGainLossReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT i.currency, count(DISTINCT r.id), COALESCE(sum(ra.amount),0)::text,
		       COALESCE(sum(ra.amount * (r.fx_rate - i.fx_rate)),0)::text,
		       COALESCE(sum(ra.amount * r.fx_rate),0)::text
		FROM receipt_allocations ra
		JOIN customer_receipts r ON r.tenant_id=ra.tenant_id AND r.id=ra.receipt_id
		JOIN sales_invoices i ON i.tenant_id=ra.tenant_id AND i.id=ra.invoice_id
		WHERE ra.tenant_id=$1 AND r.receipt_date BETWEEN $2 AND $3
		GROUP BY i.currency ORDER BY i.currency`, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	total := decimal.Zero
	totalBase := decimal.Zero
	for rows.Next() {
		var currency, allocated, gain, base string
		var receipts int
		if err := rows.Scan(&currency, &receipts, &allocated, &gain, &base); err != nil {
			a.fail(w, r, err)
			return
		}
		value := decimal.RequireFromString(gain)
		total = total.Add(value)
		baseValue := decimal.RequireFromString(base)
		totalBase = totalBase.Add(baseValue)
		out = append(out, map[string]any{"currency": currency, "receipts": receipts,
			"allocated":     decimal.RequireFromString(allocated).StringFixed(2),
			"realized_gain": value.StringFixed(2), "base_value": baseValue.StringFixed(2)})
	}
	writeData(w, http.StatusOK, map[string]any{
		"from": rg.From, "to": rg.To, "rows": out,
		"totals": map[string]string{"realized_gain": total.StringFixed(2),
			"base_value": totalBase.StringFixed(2)},
	}, nil)
}
