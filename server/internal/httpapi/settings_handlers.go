package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

// ---------------------------------------------------------------------------
// Plans and subscriptions
// ---------------------------------------------------------------------------

func (a *API) handleListPlans(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name, description, price::text, currency, billing_interval, trial_days
		FROM plans WHERE status='active' ORDER BY price`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name, price, currency, interval string
		var description *string
		var trial int
		if err := rows.Scan(&id, &code, &name, &description, &price, &currency, &interval, &trial); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "code": code, "name": name, "description": description,
			"price": price, "currency": currency, "billing_interval": interval, "trial_days": trial})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleGetSubscription(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	tenantID := p.ActiveTenant.ID
	var (
		subID, planID, planCode, planName, status, price, currency string
		trialStart, trialEnd, periodStart, periodEnd               *time.Time
		cancelAtPeriodEnd                                          bool
	)
	err := a.pool.QueryRow(r.Context(), `
		SELECT s.id, p.id, p.code, p.name, s.status, p.price::text, p.currency,
		       s.trial_start, s.trial_end, s.period_start, s.period_end, s.cancel_at_period_end
		FROM subscriptions s
		JOIN plans p ON p.id=s.plan_id
		WHERE s.tenant_id=$1
		ORDER BY s.created_at DESC LIMIT 1`, tenantID).
		Scan(&subID, &planID, &planCode, &planName, &status, &price, &currency,
			&trialStart, &trialEnd, &periodStart, &periodEnd, &cancelAtPeriodEnd)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var users, locations int
	_ = a.pool.QueryRow(r.Context(), `
		SELECT (SELECT count(*) FROM tenant_memberships WHERE tenant_id=$1 AND status='active'),
		       (SELECT count(*) FROM tenant_locations WHERE tenant_id=$1)`, tenantID).Scan(&users, &locations)
	rows, err := a.pool.Query(r.Context(), `
		SELECT feature_key, limit_value, enabled FROM plan_entitlements WHERE plan_id=$1 ORDER BY feature_key`, planID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	entitlements := []map[string]any{}
	for rows.Next() {
		var key string
		var limit *int64
		var enabled bool
		if err := rows.Scan(&key, &limit, &enabled); err != nil {
			a.fail(w, r, err)
			return
		}
		entitlements = append(entitlements, map[string]any{"feature_key": key, "limit_value": limit, "enabled": enabled})
	}
	writeData(w, http.StatusOK, map[string]any{
		"id": subID, "status": status, "plan": map[string]any{"id": planID, "code": planCode, "name": planName,
			"price": price, "currency": currency},
		"trial_start": trialStart, "trial_end": trialEnd, "period_start": periodStart,
		"period_end": periodEnd, "cancel_at_period_end": cancelAtPeriodEnd,
		"usage":        map[string]any{"users": users, "locations": locations},
		"entitlements": entitlements,
	}, nil)
}

func (a *API) handleChangeSubscription(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	// Plan changes are billing operations. Tenant owners must use the paid
	// checkout/activation flow; only platform administrators may perform direct
	// administrative plan changes.
	if !p.PlatformAdmin {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "Plan changes require a completed checkout. Use Settings → Plan to purchase or change your plan.")
		return
	}
	var req struct {
		PlanCode string `json:"plan_code"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.PlanCode = strings.ToLower(strings.TrimSpace(req.PlanCode))
	if req.PlanCode == "" {
		a.fail(w, r, invalid("plan_code", "REQUIRED", "Plan code is required."))
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var planID string
		if err := tx.QueryRow(r.Context(), `SELECT id FROM plans WHERE code=$1 AND status='active'`, req.PlanCode).Scan(&planID); err != nil {
			if err == pgx.ErrNoRows {
				return invalid("plan_code", "NOT_FOUND", "Plan was not found.")
			}
			return err
		}
		var subID, oldPlan string
		if err := tx.QueryRow(r.Context(), `
			SELECT id, plan_id FROM subscriptions WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 1 FOR UPDATE`,
			tenantID).Scan(&subID, &oldPlan); err != nil {
			return err
		}
		for _, feature := range []string{"users", "locations"} {
			var limit *int64
			if err := tx.QueryRow(r.Context(), `
				SELECT limit_value FROM plan_entitlements WHERE plan_id=$1 AND feature_key=$2`,
				planID, feature).Scan(&limit); err != nil && err != pgx.ErrNoRows {
				return err
			}
			if limit == nil {
				continue
			}
			var usage int64
			if feature == "users" {
				_ = tx.QueryRow(r.Context(), `SELECT count(*) FROM tenant_memberships WHERE tenant_id=$1 AND status='active'`, tenantID).Scan(&usage)
			} else {
				_ = tx.QueryRow(r.Context(), `SELECT count(*) FROM tenant_locations WHERE tenant_id=$1`, tenantID).Scan(&usage)
			}
			if usage > *limit {
				return invalid(feature, "LIMIT_EXCEEDED", "The selected plan does not include current "+feature+" usage.")
			}
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE subscriptions SET plan_id=$3, status=CASE WHEN status='trial' THEN 'active' ELSE status END,
			       period_start=now(), period_end=now() + interval '30 days', updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, subID, planID); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]any{"from_plan_id": oldPlan, "to_plan_id": planID})
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO subscription_events (tenant_id, subscription_id, event_type, payload)
			VALUES ($1,$2,'plan_changed',$3)`, tenantID, subID, payload); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'tenant.subscription_changed','tenant',$1,$2)`,
			tenantID, map[string]any{"plan_code": req.PlanCode}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "subscription.plan_changed", EntityType: "subscription", EntityID: &subID,
			Before: map[string]any{"plan_id": oldPlan}, After: map[string]any{"plan_id": planID},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.handleGetSubscription(w, r, p)
}

// ---------------------------------------------------------------------------
// Invitations
// ---------------------------------------------------------------------------

func (a *API) handleCreateInvitation(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "users.create") {
		return
	}
	var req struct {
		Email    string `json:"email"`
		RoleCode string `json:"role_code"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Email = auth.NormalizeEmail(req.Email)
	if !strings.Contains(req.Email, "@") || len(req.Email) > 254 {
		a.fail(w, r, invalid("email", "INVALID_FORMAT", "Enter a valid email address."))
		return
	}
	if req.RoleCode == "" {
		req.RoleCode = "worker"
	}
	tenantID := p.ActiveTenant.ID
	if err := a.checkSeatEntitlement(r.Context(), tenantID); err != nil {
		a.fail(w, r, err)
		return
	}
	var roleID string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT id FROM roles WHERE tenant_id=$1 AND code=$2`, tenantID, req.RoleCode).Scan(&roleID); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, invalid("role_code", "NOT_FOUND", "Role was not found."))
			return
		}
		a.fail(w, r, err)
		return
	}
	token, err := auth.RandomToken(32)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var invitationID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		roleIDs, _ := json.Marshal([]string{roleID})
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO invitations (tenant_id, email, role_ids, token_hash, expires_at, created_by)
			VALUES ($1,$2,$3,$4,now() + interval '7 days',$5) RETURNING id`,
			tenantID, req.Email, roleIDs, auth.HashToken(token), p.User.ID).Scan(&invitationID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'user.invited','invitation',$2,$3)`,
			tenantID, invitationID, map[string]any{"email": req.Email, "role_code": req.RoleCode}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "user.invited", EntityType: "invitation", EntityID: &invitationID,
			After:         map[string]any{"email": req.Email, "role_code": req.RoleCode},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{
		"id": invitationID, "email": req.Email, "role_code": req.RoleCode,
		"invite_url": a.cfg.FrontendURL + "/accept-invitation?token=" + token,
	}, nil)
}

func (a *API) handleListInvitations(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "users.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, email, status, expires_at, accepted_at, created_at
		FROM invitations WHERE tenant_id=$1 ORDER BY created_at DESC`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, email, status string
		var expires, created time.Time
		var acceptedPtr *time.Time
		if err := rows.Scan(&id, &email, &status, &expires, &acceptedPtr, &created); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "email": email, "status": status,
			"expires_at": expires, "accepted_at": acceptedPtr, "created_at": created})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleRevokeInvitation(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "users.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE invitations SET status='revoked'
		WHERE tenant_id=$1 AND id=$2 AND status='pending'`, p.ActiveTenant.ID, id)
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

func (a *API) handleAcceptInvitation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token       string `json:"token"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if tokenHash := auth.HashToken(req.Token); tokenHash != "" {
		var tenantID string
		if err := a.pool.QueryRow(r.Context(), `
			SELECT tenant_id FROM invitations WHERE token_hash=$1 AND status='pending'
			  AND expires_at > now()`, tokenHash).Scan(&tenantID); err == nil {
			if err := a.enforceEntitlement(r.Context(), tenantID, "users", 1); err != nil {
				a.fail(w, r, err)
				return
			}
		}
	}
	token, principal, err := a.identity.AcceptInvitation(r.Context(), req.Token, req.Password,
		req.DisplayName, r.UserAgent(), hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs)))
	if err != nil {
		if err == identity.ErrInvitationInvalid {
			writeError(w, r, http.StatusUnprocessableEntity, "INVALID_INVITATION", "This invitation is invalid or has expired.")
			return
		}
		a.fail(w, r, err)
		return
	}
	a.setSessionCookie(w, r, token, principal.ExpiresAt)
	writeData(w, http.StatusCreated, newAuthResponse(token, principal), nil)
}

// ---------------------------------------------------------------------------
// Scheduled exports
// ---------------------------------------------------------------------------

func (a *API) handleListScheduledExports(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "data.export") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, dataset, format, frequency, COALESCE(email::text,''), next_run_at, last_run_at, active, created_at
		FROM scheduled_exports WHERE tenant_id=$1 ORDER BY created_at DESC`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, dataset, format, frequency, email string
		var nextRun, created time.Time
		var lastRun *time.Time
		var active bool
		if err := rows.Scan(&id, &dataset, &format, &frequency, &email, &nextRun, &lastRun, &active, &created); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "dataset": dataset, "format": format,
			"frequency": frequency, "email": email, "next_run_at": nextRun, "last_run_at": lastRun,
			"active": active, "created_at": created})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateScheduledExport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "data.export") {
		return
	}
	var req struct {
		Dataset   string `json:"dataset"`
		Format    string `json:"format"`
		Frequency string `json:"frequency"`
		Email     string `json:"email"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, ok := exportHeaders[req.Dataset]; !ok {
		a.fail(w, r, invalid("dataset", "INVALID", "Unknown export dataset."))
		return
	}
	if req.Format == "" {
		req.Format = "csv"
	}
	if req.Format != "csv" && req.Format != "xlsx" {
		a.fail(w, r, invalid("format", "INVALID", "Format must be csv or xlsx."))
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	if req.Email != "" && !strings.Contains(req.Email, "@") {
		a.fail(w, r, invalid("email", "INVALID_FORMAT", "Enter a valid email address."))
		return
	}
	if req.Frequency == "" {
		req.Frequency = "weekly"
	}
	var interval time.Duration
	switch req.Frequency {
	case "daily":
		interval = 24 * time.Hour
	case "weekly":
		interval = 7 * 24 * time.Hour
	case "monthly":
		interval = 30 * 24 * time.Hour
	default:
		a.fail(w, r, invalid("frequency", "INVALID", "Frequency must be daily, weekly or monthly."))
		return
	}
	var id string
	err := a.pool.QueryRow(r.Context(), `
		INSERT INTO scheduled_exports (tenant_id, dataset, format, frequency, next_run_at, created_by, email)
		VALUES ($1,$2,$3,$4,now()+$5::interval,$6,NULLIF($7,'')::citext) RETURNING id`,
		p.ActiveTenant.ID, req.Dataset, req.Format, req.Frequency,
		fmt.Sprintf("%d seconds", int(interval.Seconds())), p.User.ID, req.Email).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id, "next_run_in": interval.String()}, nil)
}

func (a *API) handleDeleteScheduledExport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "data.export") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM scheduled_exports WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id)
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

func (a *API) handleListSubscriptionInvoices(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, invoice_number, invoice_date::text, description, period_start::text, period_end::text,
		       subtotal::text, tax_total::text, total::text, currency, status, paid_at::text, retry_count,
		       last_attempt_at::text, next_retry_at::text, COALESCE(tax_rate,0)::text,
		       COALESCE(cgst_total,0)::text, COALESCE(sgst_total,0)::text, COALESCE(igst_total,0)::text,
		       place_of_supply, COALESCE(supply_type,'intra'), emailed_to::text, emailed_at::text, email_status
		FROM subscription_invoices
		WHERE tenant_id = $1 ORDER BY invoice_date DESC, created_at DESC LIMIT 100`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	type invoice struct {
		ID            string  `json:"id"`
		InvoiceNumber string  `json:"invoice_number"`
		InvoiceDate   string  `json:"invoice_date"`
		Description   string  `json:"description"`
		PeriodStart   *string `json:"period_start,omitempty"`
		PeriodEnd     *string `json:"period_end,omitempty"`
		Subtotal      string  `json:"subtotal"`
		TaxTotal      string  `json:"tax_total"`
		Total         string  `json:"total"`
		Currency      string  `json:"currency"`
		Status        string  `json:"status"`
		PaidAt        *string `json:"paid_at,omitempty"`
		RetryCount    int     `json:"retry_count"`
		LastAttemptAt *string `json:"last_attempt_at,omitempty"`
		NextRetryAt   *string `json:"next_retry_at,omitempty"`
		TaxRate       string  `json:"tax_rate"`
		CGSTTotal     string  `json:"cgst_total"`
		SGSTTotal     string  `json:"sgst_total"`
		IGSTTotal     string  `json:"igst_total"`
		PlaceOfSupply *string `json:"place_of_supply,omitempty"`
		SupplyType    string  `json:"supply_type"`
		EmailedTo     *string `json:"emailed_to,omitempty"`
		EmailedAt     *string `json:"emailed_at,omitempty"`
		EmailStatus   *string `json:"email_status,omitempty"`
	}
	out := []invoice{}
	for rows.Next() {
		var item invoice
		if err := rows.Scan(&item.ID, &item.InvoiceNumber, &item.InvoiceDate, &item.Description,
			&item.PeriodStart, &item.PeriodEnd, &item.Subtotal, &item.TaxTotal, &item.Total,
			&item.Currency, &item.Status, &item.PaidAt, &item.RetryCount, &item.LastAttemptAt,
			&item.NextRetryAt, &item.TaxRate, &item.CGSTTotal, &item.SGSTTotal, &item.IGSTTotal,
			&item.PlaceOfSupply, &item.SupplyType, &item.EmailedTo, &item.EmailedAt, &item.EmailStatus); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleSubscriptionCancel(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		AtPeriodEnd bool `json:"at_period_end"`
	}
	_ = decodeOptionalJSON(w, r, &req)
	if !req.AtPeriodEnd {
		req.AtPeriodEnd = true
	}
	var subID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			UPDATE subscriptions SET cancel_at_period_end = true, updated_at = now()
			WHERE tenant_id = $1 AND status IN ('active','past_due','trial')
			  AND id = (SELECT id FROM subscriptions WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 1)
			RETURNING id`, p.ActiveTenant.ID).Scan(&subID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO subscription_events (tenant_id, subscription_id, event_type, payload)
			VALUES ($1,$2,'cancellation_scheduled','{}'::jsonb)`, p.ActiveTenant.ID, subID); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'subscription.cancellation_scheduled','subscription',$2,'{}'::jsonb)`,
			p.ActiveTenant.ID, subID)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "cancellation_scheduled"}, nil)
}

func (a *API) handleSubscriptionResume(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var subID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			UPDATE subscriptions SET cancel_at_period_end = false, updated_at = now()
			WHERE tenant_id = $1
			  AND id = (SELECT id FROM subscriptions WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 1)
			RETURNING id`, p.ActiveTenant.ID).Scan(&subID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO subscription_events (tenant_id, subscription_id, event_type, payload)
			VALUES ($1,$2,'cancellation_reversed','{}'::jsonb)`, p.ActiveTenant.ID, subID); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'subscription.cancellation_reversed','subscription',$2,'{}'::jsonb)`,
			p.ActiveTenant.ID, subID)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "active"}, nil)
}
