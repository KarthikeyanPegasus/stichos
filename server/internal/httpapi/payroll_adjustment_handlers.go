package httpapi

import (
	"context"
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

type workerAdvance struct {
	ID        string    `json:"id"`
	WorkerID  string    `json:"worker_id"`
	Kind      string    `json:"kind"`
	Principal string    `json:"principal"`
	Balance   string    `json:"balance"`
	IssuedOn  string    `json:"issued_on"`
	Notes     *string   `json:"notes,omitempty"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

func (a *API) handleListWorkerAdvances(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	workerID := r.PathValue("id")
	if _, err := uuid.Parse(workerID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, worker_id, kind, principal::text, balance::text, issued_on::text, notes, status, created_at
		FROM worker_advances WHERE tenant_id=$1 AND worker_id=$2 ORDER BY issued_on DESC`,
		p.ActiveTenant.ID, workerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []workerAdvance{}
	for rows.Next() {
		var item workerAdvance
		if err := rows.Scan(&item.ID, &item.WorkerID, &item.Kind, &item.Principal, &item.Balance,
			&item.IssuedOn, &item.Notes, &item.Status, &item.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateWorkerAdvance(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	workerID := r.PathValue("id")
	if _, err := uuid.Parse(workerID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Kind     string `json:"kind"`
		Amount   string `json:"amount"`
		IssuedOn string `json:"issued_on"`
		Notes    string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Kind == "" {
		req.Kind = "advance"
	}
	if req.Kind != "advance" && req.Kind != "loan" {
		a.fail(w, r, invalid("kind", "INVALID", "Kind must be advance or loan."))
		return
	}
	amount, err := parseDecimal(req.Amount, "amount", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	issued := time.Now()
	if strings.TrimSpace(req.IssuedOn) != "" {
		parsed, err := parseDate(req.IssuedOn, "issued_on")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		issued = parsed
	}
	tenantID := p.ActiveTenant.ID
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM workers WHERE tenant_id=$1 AND id=$2)`,
		tenantID, workerID).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO worker_advances
				(tenant_id, worker_id, kind, principal, balance, issued_on, notes, created_by)
			VALUES ($1,$2,$3,$4,$4,$5,NULLIF($6,''),$7) RETURNING id`,
			tenantID, workerID, req.Kind, amount.String(), issued, req.Notes, p.User.ID).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "worker.advance_created", EntityType: "worker_advance", EntityID: &id,
			After:         map[string]any{"worker_id": workerID, "kind": req.Kind, "amount": amount.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleDeleteWorkerAdvance(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	advanceID := r.PathValue("advanceID")
	if _, err := uuid.Parse(advanceID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM worker_advances WHERE tenant_id=$1 AND id=$2 AND balance=principal`,
		p.ActiveTenant.ID, advanceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, http.StatusConflict, "ADVANCE_IN_USE", "Only advances with no recovered amount can be deleted.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type payrollAdjustment struct {
	ID        string    `json:"id"`
	WorkerID  string    `json:"worker_id"`
	Worker    string    `json:"worker_name"`
	Type      string    `json:"type"`
	Amount    string    `json:"amount"`
	Notes     *string   `json:"notes,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

func (a *API) handleListPayrollAdjustments(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	runID := r.PathValue("id")
	if _, err := uuid.Parse(runID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT ad.id, ad.worker_id::text, l.worker_name, ad.type, ad.amount::text, ad.notes, ad.created_at
		FROM payroll_adjustments ad
		JOIN payroll_lines l ON l.tenant_id=ad.tenant_id AND l.run_id=ad.run_id AND l.worker_id=ad.worker_id
		WHERE ad.tenant_id=$1 AND ad.run_id=$2 ORDER BY ad.created_at`, p.ActiveTenant.ID, runID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []payrollAdjustment{}
	for rows.Next() {
		var item payrollAdjustment
		if err := rows.Scan(&item.ID, &item.WorkerID, &item.Worker, &item.Type, &item.Amount,
			&item.Notes, &item.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

// recalcPayrollLine applies all adjustments to one worker line and the run total.
func recalcPayrollLine(ctx context.Context, tx pgx.Tx, tenantID, runID, workerID string) error {
	var bonus, deductions, arrears, advanceRecovery, loanRepayment decimal.Decimal
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(sum(amount) FILTER (WHERE type='bonus'),0),
		       COALESCE(sum(amount) FILTER (WHERE type='deduction'),0),
		       COALESCE(sum(amount) FILTER (WHERE type='arrears'),0),
		       COALESCE(sum(amount) FILTER (WHERE type='advance_recovery'),0),
		       COALESCE(sum(amount) FILTER (WHERE type='loan_repayment'),0)
		FROM payroll_adjustments WHERE tenant_id=$1 AND run_id=$2 AND worker_id=$3`,
		tenantID, runID, workerID).Scan(&bonus, &deductions, &arrears, &advanceRecovery, &loanRepayment); err != nil {
		return err
	}
	var base decimal.Decimal
	if err := tx.QueryRow(ctx, `
		SELECT base_amount FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND worker_id=$3`,
		tenantID, runID, workerID).Scan(&base); err != nil {
		return err
	}
	net := base.Add(bonus).Add(arrears).Sub(deductions).Sub(advanceRecovery).Sub(loanRepayment)
	if net.IsNegative() {
		net = decimal.Zero
	}
	if _, err := tx.Exec(ctx, `
		UPDATE payroll_lines SET bonus=$4, deductions=$5, arrears=$6,
		       advance_recovery=$7, loan_repayment=$8, amount=$9
		WHERE tenant_id=$1 AND run_id=$2 AND worker_id=$3`,
		tenantID, runID, workerID, bonus.StringFixed(4), deductions.StringFixed(4),
		arrears.StringFixed(4), advanceRecovery.StringFixed(4), loanRepayment.StringFixed(4),
		net.StringFixed(4)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE payroll_runs SET total_amount=(SELECT COALESCE(sum(amount),0) FROM payroll_lines
		WHERE tenant_id=$1 AND run_id=$2), updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenantID, runID)
	return err
}

func (a *API) handleCreatePayrollAdjustment(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	runID := r.PathValue("id")
	if _, err := uuid.Parse(runID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		WorkerID  string `json:"worker_id"`
		Type      string `json:"type"`
		Amount    string `json:"amount"`
		AdvanceID string `json:"advance_id"`
		Notes     string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	switch req.Type {
	case "bonus", "deduction", "arrears", "advance_recovery", "loan_repayment":
	default:
		a.fail(w, r, invalid("type", "INVALID", "Unknown adjustment type."))
		return
	}
	amount, err := parseDecimal(req.Amount, "amount", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(r.Context(), `
			SELECT status FROM payroll_runs WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, runID).Scan(&status); err != nil {
			return err
		}
		if status != "draft" {
			return invalid("status", "INVALID_TRANSITION", "Adjustments can only be added to draft payroll runs.")
		}
		var workerExists bool
		if err := tx.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND worker_id=$3)`,
			tenantID, runID, req.WorkerID).Scan(&workerExists); err != nil || !workerExists {
			return invalid("worker_id", "NOT_FOUND", "Worker is not on this payroll run.")
		}
		var advanceID *string
		if req.Type == "advance_recovery" || req.Type == "loan_repayment" {
			if req.AdvanceID == "" {
				return invalid("advance_id", "REQUIRED", "Choose the advance or loan being recovered.")
			}
			var kind, balanceRaw string
			if err := tx.QueryRow(r.Context(), `
				SELECT kind, balance::text FROM worker_advances
				WHERE tenant_id=$1 AND worker_id=$2 AND id=$3 FOR UPDATE`,
				tenantID, req.WorkerID, req.AdvanceID).Scan(&kind, &balanceRaw); err != nil {
				return invalid("advance_id", "NOT_FOUND", "Advance was not found for this worker.")
			}
			expectedKind := "advance"
			if req.Type == "loan_repayment" {
				expectedKind = "loan"
			}
			if kind != expectedKind {
				return invalid("advance_id", "MISMATCH", "The selected record is not a "+expectedKind+".")
			}
			balance := decimal.RequireFromString(balanceRaw)
			if amount.GreaterThan(balance) {
				return invalid("amount", "OUT_OF_RANGE", "Recovery exceeds the remaining balance.")
			}
			newBalance := balance.Sub(amount)
			if _, err := tx.Exec(r.Context(), `
				UPDATE worker_advances SET balance=$4::numeric,
				       status=CASE WHEN $4::numeric=0 THEN 'closed' ELSE status END, updated_at=now()
				WHERE tenant_id=$1 AND worker_id=$2 AND id=$3`,
				tenantID, req.WorkerID, req.AdvanceID, newBalance.String()); err != nil {
				return err
			}
			advanceID = &req.AdvanceID
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO payroll_adjustments
				(tenant_id, run_id, worker_id, type, amount, advance_id, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8) RETURNING id`,
			tenantID, runID, req.WorkerID, req.Type, amount.String(), advanceID, req.Notes,
			p.User.ID).Scan(&id); err != nil {
			return err
		}
		if err := recalcPayrollLine(r.Context(), tx, tenantID, runID, req.WorkerID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "payroll.adjustment_added", EntityType: "payroll_adjustment", EntityID: &id,
			After:         map[string]any{"run_id": runID, "worker_id": req.WorkerID, "type": req.Type, "amount": amount.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleDeletePayrollAdjustment(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	runID, adjustmentID := r.PathValue("id"), r.PathValue("adjustmentID")
	if _, err := uuid.Parse(adjustmentID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(r.Context(), `
			SELECT status FROM payroll_runs WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, runID).Scan(&status); err != nil {
			return err
		}
		if status != "draft" {
			return invalid("status", "INVALID_TRANSITION", "Only draft payroll runs can be changed.")
		}
		var workerID string
		var amount decimal.Decimal
		var advanceID *string
		if err := tx.QueryRow(r.Context(), `
			SELECT worker_id::text, amount, advance_id::text FROM payroll_adjustments
			WHERE tenant_id=$1 AND run_id=$2 AND id=$3`, tenantID, runID, adjustmentID).
			Scan(&workerID, &amount, &advanceID); err != nil {
			return err
		}
		if advanceID != nil {
			if _, err := tx.Exec(r.Context(), `
				UPDATE worker_advances SET balance=balance+$3, status='open', updated_at=now()
				WHERE tenant_id=$1 AND id=$2`, tenantID, *advanceID, amount.String()); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			DELETE FROM payroll_adjustments WHERE tenant_id=$1 AND run_id=$2 AND id=$3`,
			tenantID, runID, adjustmentID); err != nil {
			return err
		}
		return recalcPayrollLine(r.Context(), tx, tenantID, runID, workerID)
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
