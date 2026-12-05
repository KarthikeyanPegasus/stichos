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
	"github.com/sewio/sewio/internal/partners"
)

type partner struct {
	ID                string  `json:"id"`
	Code              string  `json:"code"`
	Name              string  `json:"name"`
	ContactName       *string `json:"contact_name,omitempty"`
	Email             *string `json:"email,omitempty"`
	PartnerType       string  `json:"partner_type"`
	CommissionType    string  `json:"commission_type"`
	CommissionValue   string  `json:"commission_value"`
	Status            string  `json:"status"`
	Notes             *string `json:"notes,omitempty"`
	Tenants           int     `json:"tenants"`
	PendingCommission string  `json:"pending_commission"`
}

type partnerCommission struct {
	ID                    string     `json:"id"`
	PartnerID             string     `json:"partner_id"`
	PartnerName           string     `json:"partner_name"`
	TenantID              string     `json:"tenant_id"`
	TenantName            string     `json:"tenant_name"`
	SubscriptionInvoiceID string     `json:"subscription_invoice_id"`
	InvoiceNumber         string     `json:"invoice_number"`
	BaseAmount            string     `json:"base_amount"`
	CommissionAmount      string     `json:"commission_amount"`
	Currency              string     `json:"currency"`
	Status                string     `json:"status"`
	EarnedAt              string     `json:"earned_at"`
	SettlementID          *string    `json:"settlement_id,omitempty"`
	ApprovedAt            *time.Time `json:"approved_at,omitempty"`
	PaidAt                *time.Time `json:"paid_at,omitempty"`
}

type partnerSettlement struct {
	ID               string     `json:"id"`
	SettlementNumber string     `json:"settlement_number"`
	PartnerID        string     `json:"partner_id"`
	PartnerName      string     `json:"partner_name"`
	PeriodStart      string     `json:"period_start"`
	PeriodEnd        string     `json:"period_end"`
	CommissionTotal  string     `json:"commission_total"`
	Currency         string     `json:"currency"`
	Status           string     `json:"status"`
	Notes            *string    `json:"notes,omitempty"`
	ApprovedAt       *time.Time `json:"approved_at,omitempty"`
	PaidAt           *time.Time `json:"paid_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
}

func (a *API) handleListPartners(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT p.id, p.code, p.name, p.contact_name, p.email::text, p.partner_type,
		       p.commission_type, p.commission_value::text, p.status, p.notes,
		       (SELECT count(*) FROM partner_referrals pr WHERE pr.partner_id=p.id),
		       COALESCE((SELECT sum(commission_amount) FROM partner_commissions pc
		         WHERE pc.partner_id=p.id AND pc.status IN ('pending','approved')),0)::text
		FROM partners p ORDER BY p.name`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []partner{}
	for rows.Next() {
		var item partner
		if err := rows.Scan(&item.ID, &item.Code, &item.Name, &item.ContactName, &item.Email,
			&item.PartnerType, &item.CommissionType, &item.CommissionValue, &item.Status,
			&item.Notes, &item.Tenants, &item.PendingCommission); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreatePartner(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		Code            string `json:"code"`
		Name            string `json:"name"`
		ContactName     string `json:"contact_name"`
		Email           string `json:"email"`
		PartnerType     string `json:"partner_type"`
		CommissionType  string `json:"commission_type"`
		CommissionValue string `json:"commission_value"`
		Notes           string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	name := strings.TrimSpace(req.Name)
	if code == "" || len(code) > 40 || name == "" || len(name) > 160 {
		a.fail(w, r, invalid("code", "INVALID", "Partner code and name are required."))
		return
	}
	if req.PartnerType != "reseller" && req.PartnerType != "affiliate" {
		a.fail(w, r, invalid("partner_type", "INVALID", "Partner type must be reseller or affiliate."))
		return
	}
	if req.CommissionType != "percent" && req.CommissionType != "fixed" {
		a.fail(w, r, invalid("commission_type", "INVALID", "Commission type must be percent or fixed."))
		return
	}
	value, err := parseDecimal(req.CommissionValue, "commission_value", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if req.CommissionType == "percent" && value.GreaterThan(decimal.NewFromInt(100)) {
		a.fail(w, r, invalid("commission_value", "OUT_OF_RANGE", "A percentage commission cannot exceed 100%."))
		return
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO partners (code, name, contact_name, email, partner_type, commission_type, commission_value, notes)
		VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),$5,$6,$7,NULLIF($8,'')) RETURNING id`,
		code, name, strings.TrimSpace(req.ContactName), strings.ToLower(strings.TrimSpace(req.Email)),
		req.PartnerType, req.CommissionType, value.StringFixed(4), strings.TrimSpace(req.Notes)).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		Action: "partner.created", EntityType: "partner", EntityID: &id,
		After:         map[string]any{"code": code, "name": name, "type": req.PartnerType},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusCreated, map[string]string{"id": id, "code": code, "referral_link": "?ref=" + code}, nil)
}

func (a *API) handleGetPartner(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var item partner
	err := a.pool.QueryRow(r.Context(), `
		SELECT p.id, p.code, p.name, p.contact_name, p.email::text, p.partner_type,
		       p.commission_type, p.commission_value::text, p.status, p.notes,
		       (SELECT count(*) FROM partner_referrals pr WHERE pr.partner_id=p.id),
		       COALESCE((SELECT sum(commission_amount) FROM partner_commissions pc
		         WHERE pc.partner_id=p.id AND pc.status IN ('pending','approved')),0)::text
		FROM partners p WHERE p.id=$1`, id).Scan(&item.ID, &item.Code, &item.Name, &item.ContactName,
		&item.Email, &item.PartnerType, &item.CommissionType, &item.CommissionValue,
		&item.Status, &item.Notes, &item.Tenants, &item.PendingCommission)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	referrals := []map[string]any{}
	rows, err := a.pool.Query(r.Context(), `
		SELECT t.id, t.display_name, t.slug, pr.referral_code, pr.attributed_at
		FROM partner_referrals pr JOIN tenants t ON t.id=pr.tenant_id
		WHERE pr.partner_id=$1 ORDER BY pr.attributed_at DESC`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for rows.Next() {
		var tenantID, name, slug, code string
		var attributedAt time.Time
		if err := rows.Scan(&tenantID, &name, &slug, &code, &attributedAt); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		referrals = append(referrals, map[string]any{"tenant_id": tenantID, "tenant_name": name,
			"slug": slug, "referral_code": code, "attributed_at": attributedAt})
	}
	rows.Close()
	commissions := a.loadPartnerCommissions(r, id)
	settlements := a.loadPartnerSettlements(r, id)
	writeData(w, http.StatusOK, map[string]any{"partner": item, "referrals": referrals,
		"commissions": commissions, "settlements": settlements}, nil)
}

func (a *API) loadPartnerCommissions(r *http.Request, partnerID string) []partnerCommission {
	out := []partnerCommission{}
	rows, err := a.pool.Query(r.Context(), `
		SELECT pc.id, pc.partner_id, p.name, pc.tenant_id, t.display_name, pc.subscription_invoice_id,
		       si.invoice_number, pc.base_amount::text, pc.commission_amount::text, pc.currency,
		       pc.status, pc.earned_at::text, pc.settlement_id, pc.approved_at, pc.paid_at
		FROM partner_commissions pc
		JOIN partners p ON p.id=pc.partner_id
		JOIN tenants t ON t.id=pc.tenant_id
		JOIN subscription_invoices si ON si.id=pc.subscription_invoice_id
		WHERE pc.partner_id=$1 ORDER BY pc.earned_at DESC, pc.created_at DESC LIMIT 200`, partnerID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var item partnerCommission
		if err := rows.Scan(&item.ID, &item.PartnerID, &item.PartnerName, &item.TenantID, &item.TenantName,
			&item.SubscriptionInvoiceID, &item.InvoiceNumber, &item.BaseAmount, &item.CommissionAmount,
			&item.Currency, &item.Status, &item.EarnedAt, &item.SettlementID, &item.ApprovedAt, &item.PaidAt); err != nil {
			return out
		}
		out = append(out, item)
	}
	return out
}

func (a *API) handleListPartnerCommissions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	partnerID := strings.TrimSpace(r.URL.Query().Get("partner_id"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT pc.id, pc.partner_id, p.name, pc.tenant_id, t.display_name, pc.subscription_invoice_id,
		       si.invoice_number, pc.base_amount::text, pc.commission_amount::text, pc.currency,
		       pc.status, pc.earned_at::text, pc.settlement_id, pc.approved_at, pc.paid_at
		FROM partner_commissions pc
		JOIN partners p ON p.id=pc.partner_id
		JOIN tenants t ON t.id=pc.tenant_id
		JOIN subscription_invoices si ON si.id=pc.subscription_invoice_id
		WHERE (NULLIF($1,'')::uuid IS NULL OR pc.partner_id=NULLIF($1,'')::uuid)
		  AND ($2='' OR pc.status=$2)
		ORDER BY pc.earned_at DESC LIMIT 200`, partnerID, status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []partnerCommission{}
	for rows.Next() {
		var item partnerCommission
		if err := rows.Scan(&item.ID, &item.PartnerID, &item.PartnerName, &item.TenantID, &item.TenantName,
			&item.SubscriptionInvoiceID, &item.InvoiceNumber, &item.BaseAmount, &item.CommissionAmount,
			&item.Currency, &item.Status, &item.EarnedAt, &item.SettlementID, &item.ApprovedAt, &item.PaidAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleAccruePartnerCommissions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	created, err := partners.AccrueCommissions(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]int{"created": created}, nil)
}

func (a *API) loadPartnerSettlements(r *http.Request, partnerID string) []partnerSettlement {
	out := []partnerSettlement{}
	rows, err := a.pool.Query(r.Context(), `
		SELECT s.id, s.settlement_number, s.partner_id, p.name, s.period_start::text, s.period_end::text,
		       s.commission_total::text, s.currency, s.status, s.notes, s.approved_at, s.paid_at, s.created_at
		FROM partner_settlements s JOIN partners p ON p.id=s.partner_id
		WHERE s.partner_id=$1 ORDER BY s.created_at DESC LIMIT 100`, partnerID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var item partnerSettlement
		if err := rows.Scan(&item.ID, &item.SettlementNumber, &item.PartnerID, &item.PartnerName,
			&item.PeriodStart, &item.PeriodEnd, &item.CommissionTotal, &item.Currency, &item.Status,
			&item.Notes, &item.ApprovedAt, &item.PaidAt, &item.CreatedAt); err != nil {
			return out
		}
		out = append(out, item)
	}
	return out
}

func (a *API) handleListPartnerSettlements(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	partnerID := strings.TrimSpace(r.URL.Query().Get("partner_id"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT s.id, s.settlement_number, s.partner_id, p.name, s.period_start::text, s.period_end::text,
		       s.commission_total::text, s.currency, s.status, s.notes, s.approved_at, s.paid_at, s.created_at
		FROM partner_settlements s JOIN partners p ON p.id=s.partner_id
		WHERE (NULLIF($1,'')::uuid IS NULL OR s.partner_id=NULLIF($1,'')::uuid)
		ORDER BY s.created_at DESC LIMIT 200`, partnerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []partnerSettlement{}
	for rows.Next() {
		var item partnerSettlement
		if err := rows.Scan(&item.ID, &item.SettlementNumber, &item.PartnerID, &item.PartnerName,
			&item.PeriodStart, &item.PeriodEnd, &item.CommissionTotal, &item.Currency, &item.Status,
			&item.Notes, &item.ApprovedAt, &item.PaidAt, &item.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreatePartnerSettlement(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		PartnerID   string `json:"partner_id"`
		PeriodStart string `json:"period_start"`
		PeriodEnd   string `json:"period_end"`
		Notes       string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.PartnerID); err != nil {
		a.fail(w, r, invalid("partner_id", "INVALID", "Select a valid partner."))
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
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var totalRaw, currency string
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(sum(commission_amount),0)::text, COALESCE(max(currency),'INR')
			FROM partner_commissions WHERE partner_id=$1 AND status IN ('pending','approved')
			  AND settlement_id IS NULL AND earned_at BETWEEN $2 AND $3`,
			req.PartnerID, start.Format("2006-01-02"), end.Format("2006-01-02")).Scan(&totalRaw, &currency); err != nil {
			return err
		}
		total := decimal.RequireFromString(totalRaw)
		if !total.IsPositive() {
			return invalid("period", "NO_COMMISSIONS", "No unsettled commissions exist in this period.")
		}
		var number string
		if err := tx.QueryRow(r.Context(), `SELECT 'PS-'||lpad(nextval('partner_settlement_seq')::text,6,'0')`).Scan(&number); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO partner_settlements
				(settlement_number, partner_id, period_start, period_end, commission_total, currency, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8) RETURNING id`,
			number, req.PartnerID, start.Format("2006-01-02"), end.Format("2006-01-02"),
			total.StringFixed(4), currency, strings.TrimSpace(req.Notes), p.User.ID).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE partner_commissions SET settlement_id=$4
			WHERE partner_id=$1 AND status IN ('pending','approved') AND settlement_id IS NULL
			  AND earned_at BETWEEN $2 AND $3`,
			req.PartnerID, start.Format("2006-01-02"), end.Format("2006-01-02"), id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			ActorUserID: &p.User.ID, Action: "partner.settlement_created",
			EntityType: "partner_settlement", EntityID: &id,
			After:         map[string]any{"partner_id": req.PartnerID, "total": total.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.respondPartnerSettlement(w, r, id)
}

func (a *API) handlePartnerSettlementAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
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
	var err error
	switch req.Action {
	case "approve":
		err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
			tag, err := tx.Exec(r.Context(), `
				UPDATE partner_settlements SET status='approved', approved_at=now(), updated_at=now()
				WHERE id=$1 AND status='draft'`, id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return invalid("status", "INVALID_STATE", "Only draft settlements can be approved.")
			}
			_, err = tx.Exec(r.Context(), `
				UPDATE partner_commissions SET status='approved', approved_at=now()
				WHERE settlement_id=$1 AND status='pending'`, id)
			return err
		})
	case "pay":
		err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
			tag, err := tx.Exec(r.Context(), `
				UPDATE partner_settlements SET status='paid', approved_at=COALESCE(approved_at,now()),
				  paid_at=now(), updated_at=now()
				WHERE id=$1 AND status IN ('draft','approved')`, id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return invalid("status", "INVALID_STATE", "Settlement cannot be paid in its current state.")
			}
			_, err = tx.Exec(r.Context(), `
				UPDATE partner_commissions SET status='paid', paid_at=now()
				WHERE settlement_id=$1 AND status IN ('pending','approved')`, id)
			return err
		})
	default:
		a.fail(w, r, invalid("action", "INVALID", "Action must be approve or pay."))
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		ActorUserID: &p.User.ID, Action: "partner.settlement_" + req.Action,
		EntityType: "partner_settlement", EntityID: &id,
		CorrelationID: correlationID(r.Context()),
	})
	a.respondPartnerSettlement(w, r, id)
}

func (a *API) respondPartnerSettlement(w http.ResponseWriter, r *http.Request, id string) {
	var s partnerSettlement
	err := a.pool.QueryRow(r.Context(), `
		SELECT s.id, s.settlement_number, s.partner_id, p.name, s.period_start::text, s.period_end::text,
		       s.commission_total::text, s.currency, s.status, s.notes, s.approved_at, s.paid_at, s.created_at
		FROM partner_settlements s JOIN partners p ON p.id=s.partner_id WHERE s.id=$1`, id).
		Scan(&s.ID, &s.SettlementNumber, &s.PartnerID, &s.PartnerName, &s.PeriodStart, &s.PeriodEnd,
			&s.CommissionTotal, &s.Currency, &s.Status, &s.Notes, &s.ApprovedAt, &s.PaidAt, &s.CreatedAt)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	commissions := a.loadPartnerCommissions(r, s.PartnerID)
	lines := []partnerCommission{}
	for _, item := range commissions {
		if item.SettlementID != nil && *item.SettlementID == id {
			lines = append(lines, item)
		}
	}
	writeData(w, http.StatusOK, map[string]any{"settlement": s, "commissions": lines}, nil)
}
