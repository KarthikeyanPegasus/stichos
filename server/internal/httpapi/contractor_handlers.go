package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

type contractor struct {
	ID        string  `json:"id"`
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Phone     *string `json:"phone,omitempty"`
	Specialty *string `json:"specialty,omitempty"`
	RateType  string  `json:"rate_type"`
	Rate      string  `json:"rate"`
	Status    string  `json:"status"`
	Notes     *string `json:"notes,omitempty"`
}

type contractorOutput struct {
	ID               string     `json:"id"`
	ContractorID     string     `json:"contractor_id"`
	ContractorName   string     `json:"contractor_name"`
	WorkOrderID      *string    `json:"work_order_id,omitempty"`
	Operation        string     `json:"operation"`
	OutputDate       string     `json:"output_date"`
	Quantity         string     `json:"quantity"`
	RejectedQuantity string     `json:"rejected_quantity"`
	Hours            string     `json:"hours"`
	Rate             string     `json:"rate"`
	Amount           string     `json:"amount"`
	Status           string     `json:"status"`
	SettlementID     *string    `json:"settlement_id,omitempty"`
	Notes            *string    `json:"notes,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	ApprovedAt       *time.Time `json:"approved_at,omitempty"`
}

type contractorSettlement struct {
	ID               string     `json:"id"`
	SettlementNumber string     `json:"settlement_number"`
	ContractorID     string     `json:"contractor_id"`
	ContractorName   string     `json:"contractor_name"`
	PeriodStart      string     `json:"period_start"`
	PeriodEnd        string     `json:"period_end"`
	OutputAmount     string     `json:"output_amount"`
	Deductions       string     `json:"deductions"`
	NetAmount        string     `json:"net_amount"`
	Status           string     `json:"status"`
	Notes            *string    `json:"notes,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	ApprovedAt       *time.Time `json:"approved_at,omitempty"`
	PaidAt           *time.Time `json:"paid_at,omitempty"`
}

func (a *API) handleListContractors(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	active := strings.TrimSpace(r.URL.Query().Get("status"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name, phone, specialty, rate_type, rate::text, status, notes
		FROM contractors WHERE tenant_id=$1 AND ($2='' OR status=$2) ORDER BY name`, p.ActiveTenant.ID, active)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []contractor{}
	for rows.Next() {
		var c contractor
		if err := rows.Scan(&c.ID, &c.Code, &c.Name, &c.Phone, &c.Specialty, &c.RateType, &c.Rate, &c.Status, &c.Notes); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, c)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateContractor(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.create") {
		return
	}
	var req struct {
		Name      string `json:"name"`
		Phone     string `json:"phone"`
		Specialty string `json:"specialty"`
		RateType  string `json:"rate_type"`
		Rate      string `json:"rate"`
		Notes     string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 160 {
		a.fail(w, r, invalid("name", "INVALID", "Contractor or team name is required."))
		return
	}
	rateType := strings.TrimSpace(req.RateType)
	if rateType == "" {
		rateType = "per_piece"
	}
	if rateType != "per_piece" && rateType != "per_hour" && rateType != "per_day" && rateType != "fixed" {
		a.fail(w, r, invalid("rate_type", "INVALID", "Rate type must be per_piece, per_hour, per_day or fixed."))
		return
	}
	rate, err := parseDecimal(req.Rate, "rate", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var created contractor
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		code, err := numbering.Next(r.Context(), tx, tenantID, "contractor", "CNT-", 4)
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO contractors (tenant_id, code, name, phone, specialty, rate_type, rate, notes, created_by)
			VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),$6,$7,NULLIF($8,''),$9) RETURNING id`,
			tenantID, code, name, strings.TrimSpace(req.Phone), strings.TrimSpace(req.Specialty),
			rateType, rate.StringFixed(4), strings.TrimSpace(req.Notes), p.User.ID).Scan(&id); err != nil {
			return err
		}
		created, err = scanContractor(tx.QueryRow(r.Context(), `
			SELECT id, code, name, phone, specialty, rate_type, rate::text, status, notes
			FROM contractors WHERE tenant_id=$1 AND id=$2`, tenantID, id))
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "contractor.created", EntityType: "contractor", EntityID: &id,
			After:         map[string]any{"code": code, "name": name, "rate_type": rateType},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, created, nil)
}

func scanContractor(row rowScanner) (contractor, error) {
	var c contractor
	err := row.Scan(&c.ID, &c.Code, &c.Name, &c.Phone, &c.Specialty, &c.RateType, &c.Rate, &c.Status, &c.Notes)
	return c, err
}

const contractorOutputSelect = `
	SELECT o.id, o.contractor_id, c.name, o.work_order_id, o.operation, o.output_date::text,
	       o.quantity::text, o.rejected_quantity::text, o.hours::text, o.rate::text, o.amount::text,
	       o.status, o.settlement_id, o.notes, o.created_at, o.approved_at
	FROM contractor_outputs o
	JOIN contractors c ON c.tenant_id=o.tenant_id AND c.id=o.contractor_id`

func scanContractorOutput(row rowScanner) (contractorOutput, error) {
	var o contractorOutput
	err := row.Scan(&o.ID, &o.ContractorID, &o.ContractorName, &o.WorkOrderID, &o.Operation,
		&o.OutputDate, &o.Quantity, &o.RejectedQuantity, &o.Hours, &o.Rate, &o.Amount,
		&o.Status, &o.SettlementID, &o.Notes, &o.CreatedAt, &o.ApprovedAt)
	return o, err
}

func (a *API) handleListContractorOutputs(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	contractorID := strings.TrimSpace(r.URL.Query().Get("contractor_id"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	rows, err := a.pool.Query(r.Context(), contractorOutputSelect+`
		WHERE o.tenant_id=$1
		  AND (NULLIF($2,'')::uuid IS NULL OR o.contractor_id=NULLIF($2,'')::uuid)
		  AND ($3='' OR o.status=$3)
		ORDER BY o.output_date DESC, o.created_at DESC LIMIT 300`, p.ActiveTenant.ID, contractorID, status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []contractorOutput{}
	for rows.Next() {
		item, err := scanContractorOutput(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateContractorOutput(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	var req struct {
		ContractorID     string `json:"contractor_id"`
		WorkOrderID      string `json:"work_order_id"`
		Operation        string `json:"operation"`
		OutputDate       string `json:"output_date"`
		Quantity         string `json:"quantity"`
		RejectedQuantity string `json:"rejected_quantity"`
		Hours            string `json:"hours"`
		Rate             string `json:"rate"`
		Notes            string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.ContractorID); err != nil {
		a.fail(w, r, invalid("contractor_id", "INVALID", "Select a valid contractor."))
		return
	}
	operation := strings.TrimSpace(req.Operation)
	if operation == "" || len(operation) > 200 {
		a.fail(w, r, invalid("operation", "INVALID", "Operation or work description is required."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var rateType string
	var contractorRate string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT rate_type, rate::text FROM contractors WHERE tenant_id=$1 AND id=$2 AND status='active'`,
		tenantID, req.ContractorID).Scan(&rateType, &contractorRate); err != nil {
		a.fail(w, r, invalid("contractor_id", "NOT_FOUND", "Active contractor was not found."))
		return
	}
	date := time.Now().Format("2006-01-02")
	if strings.TrimSpace(req.OutputDate) != "" {
		if _, err := time.Parse("2006-01-02", strings.TrimSpace(req.OutputDate)); err != nil {
			a.fail(w, r, invalid("output_date", "INVALID", "Output date must be YYYY-MM-DD."))
			return
		}
		date = strings.TrimSpace(req.OutputDate)
	}
	quantity := decimal.Zero
	if strings.TrimSpace(req.Quantity) != "" {
		parsed, err := parseDecimal(req.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		quantity = parsed
	}
	rejected := decimal.Zero
	if strings.TrimSpace(req.RejectedQuantity) != "" {
		parsed, err := parseDecimal(req.RejectedQuantity, "rejected_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		rejected = parsed
	}
	if rejected.GreaterThan(quantity) {
		a.fail(w, r, invalid("rejected_quantity", "OUT_OF_RANGE", "Rejected quantity cannot exceed total quantity."))
		return
	}
	hours := decimal.Zero
	if strings.TrimSpace(req.Hours) != "" {
		parsed, err := parseDecimal(req.Hours, "hours", decimal.Zero, decimal.NewFromInt(100_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		hours = parsed
	}
	rate := decimal.RequireFromString(contractorRate)
	if strings.TrimSpace(req.Rate) != "" {
		parsed, err := parseDecimal(req.Rate, "rate", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		rate = parsed
	}
	var amount decimal.Decimal
	switch rateType {
	case "per_piece":
		amount = quantity.Sub(rejected).Mul(rate)
	case "per_hour":
		amount = hours.Mul(rate)
	case "per_day":
		amount = quantity.Mul(rate)
	default:
		amount = rate
	}
	amount = amount.Round(4)
	var workOrderID any
	if strings.TrimSpace(req.WorkOrderID) != "" {
		if _, err := uuid.Parse(req.WorkOrderID); err != nil {
			a.fail(w, r, invalid("work_order_id", "INVALID", "Work order is invalid."))
			return
		}
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM work_orders WHERE tenant_id=$1 AND id=$2)`,
			tenantID, req.WorkOrderID).Scan(&exists); err != nil || !exists {
			a.fail(w, r, invalid("work_order_id", "NOT_FOUND", "Work order was not found."))
			return
		}
		workOrderID = req.WorkOrderID
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO contractor_outputs
			(tenant_id, contractor_id, work_order_id, operation, output_date, quantity, rejected_quantity,
			 hours, rate, amount, notes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,''),$12) RETURNING id`,
		tenantID, req.ContractorID, workOrderID, operation, date, quantity.String(), rejected.String(),
		hours.String(), rate.StringFixed(4), amount.StringFixed(4), strings.TrimSpace(req.Notes), p.User.ID).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	item, err := scanContractorOutput(a.pool.QueryRow(r.Context(), contractorOutputSelect+`
		WHERE o.tenant_id=$1 AND o.id=$2`, tenantID, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "contractor.output_recorded", EntityType: "contractor_output", EntityID: &id,
		After: map[string]any{"contractor_id": req.ContractorID, "quantity": quantity.String(),
			"amount": amount.StringFixed(2), "rate_type": rateType},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusCreated, item, nil)
}

func (a *API) handleApproveContractorOutput(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE contractor_outputs SET status='approved', approved_by=$3, approved_at=now()
		WHERE tenant_id=$1 AND id=$2 AND status='pending'`, tenantID, id, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, invalid("status", "INVALID_STATE", "Only pending output can be approved."))
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "contractor.output_approved", EntityType: "contractor_output", EntityID: &id,
		CorrelationID: correlationID(r.Context()),
	})
	item, err := scanContractorOutput(a.pool.QueryRow(r.Context(), contractorOutputSelect+`
		WHERE o.tenant_id=$1 AND o.id=$2`, tenantID, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, item, nil)
}

func (a *API) handleListContractorSettlements(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	contractorID := strings.TrimSpace(r.URL.Query().Get("contractor_id"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT s.id, s.settlement_number, s.contractor_id, c.name, s.period_start::text, s.period_end::text,
		       s.output_amount::text, s.deductions::text, s.net_amount::text, s.status, s.notes,
		       s.created_at, s.approved_at, s.paid_at
		FROM contractor_settlements s
		JOIN contractors c ON c.tenant_id=s.tenant_id AND c.id=s.contractor_id
		WHERE s.tenant_id=$1 AND (NULLIF($2,'')::uuid IS NULL OR s.contractor_id=NULLIF($2,'')::uuid)
		ORDER BY s.created_at DESC LIMIT 100`, p.ActiveTenant.ID, contractorID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []contractorSettlement{}
	for rows.Next() {
		var s contractorSettlement
		if err := rows.Scan(&s.ID, &s.SettlementNumber, &s.ContractorID, &s.ContractorName,
			&s.PeriodStart, &s.PeriodEnd, &s.OutputAmount, &s.Deductions, &s.NetAmount,
			&s.Status, &s.Notes, &s.CreatedAt, &s.ApprovedAt, &s.PaidAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, s)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateContractorSettlement(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	var req struct {
		ContractorID string `json:"contractor_id"`
		PeriodStart  string `json:"period_start"`
		PeriodEnd    string `json:"period_end"`
		Deductions   string `json:"deductions"`
		Notes        string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.ContractorID); err != nil {
		a.fail(w, r, invalid("contractor_id", "INVALID", "Select a valid contractor."))
		return
	}
	start, err := time.Parse("2006-01-02", strings.TrimSpace(req.PeriodStart))
	if err != nil {
		a.fail(w, r, invalid("period_start", "INVALID", "Period start must be YYYY-MM-DD."))
		return
	}
	end, err := time.Parse("2006-01-02", strings.TrimSpace(req.PeriodEnd))
	if err != nil || end.Before(start) {
		a.fail(w, r, invalid("period_end", "INVALID", "Period end must be on or after the start date."))
		return
	}
	deductions := decimal.Zero
	if strings.TrimSpace(req.Deductions) != "" {
		deductions, err = parseDecimal(req.Deductions, "deductions", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM contractors WHERE tenant_id=$1 AND id=$2)`,
			tenantID, req.ContractorID).Scan(&exists); err != nil || !exists {
			return invalid("contractor_id", "NOT_FOUND", "Contractor was not found.")
		}
		var outputAmountRaw string
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(sum(amount),0)::text FROM contractor_outputs
			WHERE tenant_id=$1 AND contractor_id=$2 AND status='approved' AND settlement_id IS NULL
			  AND output_date BETWEEN $3 AND $4`,
			tenantID, req.ContractorID, start.Format("2006-01-02"), end.Format("2006-01-02")).Scan(&outputAmountRaw); err != nil {
			return err
		}
		outputAmount := decimal.RequireFromString(outputAmountRaw)
		if !outputAmount.IsPositive() {
			return invalid("period", "NO_OUTPUT", "No approved unsettled output exists in this period.")
		}
		net := outputAmount.Sub(deductions)
		if net.IsNegative() {
			return invalid("deductions", "OUT_OF_RANGE", "Deductions cannot exceed the output amount.")
		}
		number, err := numbering.Next(r.Context(), tx, tenantID, "contractor_settlement", "CS-", 4)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO contractor_settlements
				(tenant_id, settlement_number, contractor_id, period_start, period_end, output_amount,
				 deductions, net_amount, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10) RETURNING id`,
			tenantID, number, req.ContractorID, start.Format("2006-01-02"), end.Format("2006-01-02"),
			outputAmount.StringFixed(4), deductions.StringFixed(4), net.StringFixed(4),
			strings.TrimSpace(req.Notes), p.User.ID).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE contractor_outputs SET status='settled', settlement_id=$5
			WHERE tenant_id=$1 AND contractor_id=$2 AND status='approved' AND settlement_id IS NULL
			  AND output_date BETWEEN $3 AND $4`,
			tenantID, req.ContractorID, start.Format("2006-01-02"), end.Format("2006-01-02"), id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "contractor.settlement_created", EntityType: "contractor_settlement", EntityID: &id,
			After: map[string]any{"contractor_id": req.ContractorID, "output_amount": outputAmount.StringFixed(2),
				"deductions": deductions.StringFixed(2), "net": net.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.respondContractorSettlement(w, r, tenantID, id, p)
}

func (a *API) handleContractorSettlementDecision(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var tag interface{ RowsAffected() int64 }
	var err error
	switch req.Action {
	case "approve":
		tag, err = a.pool.Exec(r.Context(), `
			UPDATE contractor_settlements SET status='approved', approved_by=$3, approved_at=now(), updated_at=now()
			WHERE tenant_id=$1 AND id=$2 AND status='draft'`, tenantID, id, p.User.ID)
	case "pay":
		tag, err = a.pool.Exec(r.Context(), `
			UPDATE contractor_settlements SET status='paid', approved_by=COALESCE(approved_by,$3),
			  approved_at=COALESCE(approved_at,now()), paid_at=now(), updated_at=now()
			WHERE tenant_id=$1 AND id=$2 AND status IN ('draft','approved')`, tenantID, id, p.User.ID)
	default:
		a.fail(w, r, invalid("action", "INVALID", "Action must be approve or pay."))
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, invalid("status", "INVALID_STATE", "Settlement cannot perform this action in its current state."))
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "contractor.settlement_" + req.Action + "d", EntityType: "contractor_settlement", EntityID: &id,
		CorrelationID: correlationID(r.Context()),
	})
	a.respondContractorSettlement(w, r, tenantID, id, p)
}

func (a *API) respondContractorSettlement(w http.ResponseWriter, r *http.Request, tenantID, id string, p identity.Principal) {
	var s contractorSettlement
	err := a.pool.QueryRow(r.Context(), `
		SELECT s.id, s.settlement_number, s.contractor_id, c.name, s.period_start::text, s.period_end::text,
		       s.output_amount::text, s.deductions::text, s.net_amount::text, s.status, s.notes,
		       s.created_at, s.approved_at, s.paid_at
		FROM contractor_settlements s
		JOIN contractors c ON c.tenant_id=s.tenant_id AND c.id=s.contractor_id
		WHERE s.tenant_id=$1 AND s.id=$2`, tenantID, id).Scan(&s.ID, &s.SettlementNumber, &s.ContractorID,
		&s.ContractorName, &s.PeriodStart, &s.PeriodEnd, &s.OutputAmount, &s.Deductions, &s.NetAmount,
		&s.Status, &s.Notes, &s.CreatedAt, &s.ApprovedAt, &s.PaidAt)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), contractorOutputSelect+`
		WHERE o.tenant_id=$1 AND o.settlement_id=$2 ORDER BY o.output_date`, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	outputs := []contractorOutput{}
	for rows.Next() {
		item, err := scanContractorOutput(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		outputs = append(outputs, item)
	}
	writeData(w, http.StatusOK, map[string]any{"settlement": s, "outputs": outputs}, nil)
}
