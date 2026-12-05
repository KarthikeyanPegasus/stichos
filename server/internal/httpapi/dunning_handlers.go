package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/dunning"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListDunningRules(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	rules, err := dunning.Rules(r.Context(), a.pool, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rules, nil)
}

func (a *API) handleSaveDunningRules(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.edit") {
		return
	}
	var req struct {
		Rules []struct {
			Name       string `json:"name"`
			DaysOffset int    `json:"days_offset"`
			Enabled    bool   `json:"enabled"`
			Subject    string `json:"template_subject"`
			Body       string `json:"template_body"`
		} `json:"rules"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Rules) == 0 || len(req.Rules) > 20 {
		a.fail(w, r, invalid("rules", "OUT_OF_RANGE", "Provide between 1 and 20 reminder rules."))
		return
	}
	tenantID := p.ActiveTenant.ID
	if _, err := dunning.Rules(r.Context(), a.pool, tenantID); err != nil {
		a.fail(w, r, err)
		return
	}
	for _, rule := range req.Rules {
		name := strings.TrimSpace(rule.Name)
		if name == "" || len(name) > 120 {
			a.fail(w, r, invalid("name", "INVALID", "Each rule needs a name."))
			return
		}
		if rule.DaysOffset < -30 || rule.DaysOffset > 120 {
			a.fail(w, r, invalid("days_offset", "OUT_OF_RANGE", "Days offset must be between -30 and 120."))
			return
		}
		if _, err := a.pool.Exec(r.Context(), `
			INSERT INTO dunning_rules (tenant_id, name, days_offset, enabled, template_subject, template_body)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (tenant_id, name) DO UPDATE
			SET days_offset=EXCLUDED.days_offset, enabled=EXCLUDED.enabled,
			    template_subject=EXCLUDED.template_subject, template_body=EXCLUDED.template_body,
			    updated_at=now()`, tenantID, name, rule.DaysOffset, rule.Enabled,
			strings.TrimSpace(rule.Subject), strings.TrimSpace(rule.Body)); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	rules, err := dunning.Rules(r.Context(), a.pool, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rules, nil)
}

func (a *API) handleRunDunning(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.edit") {
		return
	}
	var req struct {
		DryRun bool `json:"dry_run"`
	}
	_ = decodeJSON(w, r, &req)
	tenantID := p.ActiveTenant.ID
	result, err := dunning.ProcessTenant(r.Context(), a.pool, tenantID, req.DryRun)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !req.DryRun {
		_ = audit.Record(r.Context(), a.pool, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "billing.dunning_run", EntityType: "dunning",
			After: map[string]any{"queued": result.Queued, "considered": result.Considered,
				"rules": result.Rules},
			CorrelationID: correlationID(r.Context()),
		})
	}
	writeData(w, http.StatusOK, map[string]any{"dry_run": req.DryRun, "rules": result.Rules,
		"considered": result.Considered, "queued": result.Queued, "skipped": result.Skipped}, nil)
}

func (a *API) handleListDunningLog(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	invoiceID := strings.TrimSpace(r.URL.Query().Get("invoice_id"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.invoice_id, i.invoice_number, i.customer_name, l.rule_name, l.channel,
		       l.status, COALESCE(l.recipient,''), l.created_at
		FROM dunning_log l JOIN sales_invoices i ON i.tenant_id=l.tenant_id AND i.id=l.invoice_id
		WHERE l.tenant_id=$1 AND (NULLIF($2,'')::uuid IS NULL OR l.invoice_id=NULLIF($2,'')::uuid)
		ORDER BY l.created_at DESC LIMIT 100`, p.ActiveTenant.ID, invoiceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, invoice, number, customer, rule, channel, status, recipient string
		var createdAt time.Time
		if err := rows.Scan(&id, &invoice, &number, &customer, &rule, &channel, &status, &recipient, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "invoice_id": invoice, "invoice_number": number,
			"customer_name": customer, "rule_name": rule, "channel": channel,
			"status": status, "recipient": recipient, "created_at": createdAt})
	}
	writeData(w, http.StatusOK, out, nil)
}
