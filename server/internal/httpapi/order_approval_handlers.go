package httpapi

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListOrderApprovalRules(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, name, min_amount::text, COALESCE(max_amount::text,''), active
		FROM order_approval_rules WHERE tenant_id=$1 ORDER BY min_amount`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, min, max string
		var active bool
		if err := rows.Scan(&id, &name, &min, &max, &active); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "name": name, "min_amount": min,
			"max_amount": max, "active": active})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleSaveOrderApprovalRules(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.edit") {
		return
	}
	var req struct {
		Rules []struct {
			Name      string `json:"name"`
			MinAmount string `json:"min_amount"`
			MaxAmount string `json:"max_amount"`
			Active    bool   `json:"active"`
		} `json:"rules"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Rules) == 0 || len(req.Rules) > 20 {
		a.fail(w, r, invalid("rules", "OUT_OF_RANGE", "Provide between 1 and 20 approval rules."))
		return
	}
	tenantID := p.ActiveTenant.ID
	for _, rule := range req.Rules {
		name := strings.TrimSpace(rule.Name)
		if name == "" || len(name) > 120 {
			a.fail(w, r, invalid("name", "INVALID", "Each rule needs a name."))
			return
		}
		minAmount, err := parseDecimal(defaultZeroString(rule.MinAmount), "min_amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		var maxAmount any
		if strings.TrimSpace(rule.MaxAmount) != "" {
			parsed, err := parseDecimal(rule.MaxAmount, "max_amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
			if err != nil {
				a.fail(w, r, err)
				return
			}
			maxAmount = parsed.StringFixed(4)
		}
		if _, err := a.pool.Exec(r.Context(), `
			INSERT INTO order_approval_rules (tenant_id, name, min_amount, max_amount, active)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (tenant_id, name) DO UPDATE SET min_amount=EXCLUDED.min_amount,
			  max_amount=EXCLUDED.max_amount, active=EXCLUDED.active, updated_at=now()`,
			tenantID, name, minAmount.StringFixed(4), maxAmount, rule.Active); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	writeData(w, http.StatusOK, map[string]string{"status": "saved"}, nil)
}

func (a *API) handleOrderApproval(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.approve") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Decision string `json:"decision"`
		Notes    string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Decision != "approve" && req.Decision != "reject" {
		a.fail(w, r, invalid("decision", "INVALID", "Decision must be approve or reject."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var status, approvalStatus string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status, approval_status FROM sales_orders WHERE tenant_id=$1 AND id=$2`,
		tenantID, id).Scan(&status, &approvalStatus); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if approvalStatus != "pending" {
		a.fail(w, r, invalid("approval", "INVALID_STATE", "Only pending orders can be approved or rejected."))
		return
	}
	if req.Decision == "approve" {
		_, err := a.pool.Exec(r.Context(), `
			UPDATE sales_orders SET approval_status='approved', credit_hold=false, approval_notes=NULLIF($3,''),
			    approved_by=$4, approved_at=now(), version=version+1
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, req.Notes, p.User.ID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	} else {
		_, err := a.pool.Exec(r.Context(), `
			UPDATE sales_orders SET approval_status='rejected', status='cancelled',
			    approval_notes=NULLIF($3,''), approved_by=$4, approved_at=now(), version=version+1
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, req.Notes, p.User.ID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "sales_order.approval_" + req.Decision, EntityType: "sales_order", EntityID: &id,
		After:         map[string]any{"decision": req.Decision, "notes": req.Notes},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusOK, map[string]string{"approval_status": map[string]string{"approve": "approved", "reject": "rejected"}[req.Decision]}, nil)
}
