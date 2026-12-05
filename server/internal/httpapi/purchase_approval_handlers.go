package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListApprovalRules(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, name, min_amount::text, COALESCE(max_amount::text,''), min_approvals, active
		FROM purchase_approval_rules WHERE tenant_id=$1 ORDER BY min_amount, name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, minAmount, maxAmount string
		var approvals int
		var active bool
		if err := rows.Scan(&id, &name, &minAmount, &maxAmount, &approvals, &active); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "name": name, "min_amount": minAmount,
			"max_amount": maxAmount, "min_approvals": approvals, "active": active})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleSaveApprovalRules(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.approve") {
		return
	}
	var req struct {
		Rules []struct {
			Name         string `json:"name"`
			MinAmount    string `json:"min_amount"`
			MaxAmount    string `json:"max_amount"`
			MinApprovals int    `json:"min_approvals"`
			Active       bool   `json:"active"`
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
		if rule.MinApprovals < 1 || rule.MinApprovals > 5 {
			a.fail(w, r, invalid("min_approvals", "OUT_OF_RANGE", "Approvals must be between 1 and 5."))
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
			if parsed.LessThan(minAmount) {
				a.fail(w, r, invalid("max_amount", "OUT_OF_RANGE", "Maximum amount must not be below the minimum."))
				return
			}
			maxAmount = parsed.StringFixed(4)
		}
		if _, err := a.pool.Exec(r.Context(), `
			INSERT INTO purchase_approval_rules (tenant_id, name, min_amount, max_amount, min_approvals, active)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (tenant_id, name) DO UPDATE
			SET min_amount=EXCLUDED.min_amount, max_amount=EXCLUDED.max_amount,
			    min_approvals=EXCLUDED.min_approvals, active=EXCLUDED.active, updated_at=now()`,
			tenantID, name, minAmount.StringFixed(4), maxAmount, rule.MinApprovals, rule.Active); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	writeData(w, http.StatusOK, map[string]string{"status": "saved"}, nil)
}

func (a *API) createPurchaseApprovalSteps(ctx context.Context, tx pgx.Tx, tenantID, poID string, amount decimal.Decimal) error {
	var ruleID string
	var approvals int
	err := tx.QueryRow(ctx, `
		SELECT id::text, min_approvals FROM purchase_approval_rules
		WHERE tenant_id=$1 AND active AND min_amount <= $2
		  AND (max_amount IS NULL OR max_amount >= $2)
		ORDER BY min_amount DESC LIMIT 1`, tenantID, amount.StringFixed(4)).Scan(&ruleID, &approvals)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	for step := 1; step <= approvals; step++ {
		if _, err := tx.Exec(ctx, `
			INSERT INTO purchase_order_approvals (tenant_id, purchase_order_id, step)
			VALUES ($1,$2,$3) ON CONFLICT (tenant_id, purchase_order_id, step) DO NOTHING`,
			tenantID, poID, step); err != nil {
			return err
		}
	}
	_, _ = tx.Exec(ctx, `UPDATE purchase_orders SET notes=COALESCE(notes,'') WHERE tenant_id=$1 AND id=$2`, tenantID, poID)
	return nil
}

func (a *API) handlePurchaseApprovalStep(w http.ResponseWriter, r *http.Request, p identity.Principal, current string) bool {
	id := r.PathValue("id")
	var stepID string
	var step int
	err := a.pool.QueryRow(r.Context(), `
		SELECT id::text, step FROM purchase_order_approvals
		WHERE tenant_id=$1 AND purchase_order_id=$2 AND status='pending' ORDER BY step LIMIT 1`,
		p.ActiveTenant.ID, id).Scan(&stepID, &step)
	if err != nil {
		return false
	}
	var reason string
	var body struct {
		Reason string `json:"reason"`
	}
	_ = decodeJSON(w, r, &body)
	reason = strings.TrimSpace(body.Reason)
	tenantID := p.ActiveTenant.ID
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE purchase_order_approvals SET status='approved', decided_by=$3, reason=NULLIF($4,''), decided_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, stepID, p.User.ID, reason); err != nil {
			return err
		}
		var pending int
		if err := tx.QueryRow(r.Context(), `
			SELECT count(*) FROM purchase_order_approvals
			WHERE tenant_id=$1 AND purchase_order_id=$2 AND status='pending'`, tenantID, id).Scan(&pending); err != nil {
			return err
		}
		next := "pending_approval"
		if pending == 0 {
			next = "approved"
			if _, err := tx.Exec(r.Context(), `
				UPDATE purchase_orders SET status='approved', approved_by=$3, approved_at=now(), version=version+1
				WHERE tenant_id=$1 AND id=$2`, tenantID, id, p.User.ID); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "purchase_order.approval_step", EntityType: "purchase_order", EntityID: &id,
			After:         map[string]any{"step": step, "remaining": pending, "status": next, "reason": reason},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return true
	}
	po, err := a.loadPurchaseOrder(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return true
	}
	writeData(w, http.StatusOK, po, nil)
	return true
}

func (a *API) handleListPurchaseApprovals(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT a.id, a.step, a.status, COALESCE(u.display_name,''), COALESCE(a.reason,''), a.decided_at
		FROM purchase_order_approvals a
		LEFT JOIN users u ON u.id=a.decided_by
		WHERE a.tenant_id=$1 AND a.purchase_order_id=$2 ORDER BY a.step`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var approvalID, status, decidedBy, reason string
		var step int
		var decidedAt any
		if err := rows.Scan(&approvalID, &step, &status, &decidedBy, &reason, &decidedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": approvalID, "step": step, "status": status,
			"decided_by": decidedBy, "reason": reason, "decided_at": decidedAt})
	}
	writeData(w, http.StatusOK, out, nil)
}
