package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	// decimal used for payment attribution revenue

	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

type crmSignupInput struct {
	UserID             string
	TenantID           string
	Email              string
	DisplayName        string
	BusinessName       string
	AttributionToken   string
	CouponCode         string
	RegistrationSource string
}

type crmTouch struct {
	clickID, campaignID, emailLogID string
	clickedAt                       time.Time
}

// attributeCRMSignup performs server-side signup attribution using the opaque
// click token (if present) and verified registration email matching. It records
// signup/trial campaign conversions, links the real tenant to the CRM lead, and
// applies a coupon if supplied. Errors are logged and never block registration.
func (a *API) attributeCRMSignup(ctx context.Context, in crmSignupInput) {
	if err := a.attributeCRMSignupTx(ctx, in); err != nil {
		slog.WarnContext(ctx, "crm signup attribution failed", "error", err, "tenant", in.TenantID)
	}
}

func (a *API) attributeCRMSignupTx(ctx context.Context, in crmSignupInput) error {
	email := crm.NormalizeEmail(in.Email)
	if email == "" || in.TenantID == "" {
		return nil
	}
	now := time.Now()
	settings, _ := loadCRMSettings(ctx, a.pool)
	model := settingString(settings, "attribution_model", "last_touch")
	if model != "first_touch" && model != "last_touch" {
		model = "last_touch"
	}
	windowDays := settingInt(settings, "attribution_window_days", 30)
	if windowDays <= 0 {
		windowDays = 30
	}
	unmatchedAction := settingString(settings, "signup_unmatched_action", "record_unattributed")
	couponCode := crm.NormalizeCouponCode(in.CouponCode)
	return database.WithTx(ctx, a.pool, func(tx pgx.Tx) error {
		var alreadyAttributed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM crm_signup_attributions WHERE tenant_id=$1)`, in.TenantID).Scan(&alreadyAttributed); err != nil {
			return err
		}
		if alreadyAttributed {
			return nil
		}

		// Resolve the opaque click token, enforcing expiry and click window.
		var tokenID, tokenLeadID, tokenCampaignID, tokenEmailLogID, tokenClickID, tokenCoupon string
		var tokenClickedAt *time.Time
		tokenValid := false
		if rawToken := strings.TrimSpace(in.AttributionToken); rawToken != "" {
			var clickedAt *time.Time
			var expiresAt time.Time
			var usedAt *time.Time
			err := tx.QueryRow(ctx, `
				SELECT t.id::text, COALESCE(t.lead_id::text,''), COALESCE(t.campaign_id::text,''),
				       COALESCE(t.email_log_id::text,''), COALESCE(t.click_id::text,''),
				       COALESCE(t.coupon_code,''), t.expires_at, t.used_at,
				       (SELECT c.clicked_at FROM crm_email_clicks c WHERE c.id=t.click_id)
				FROM crm_attribution_tokens t WHERE t.token=$1`, rawToken).
				Scan(&tokenID, &tokenLeadID, &tokenCampaignID, &tokenEmailLogID, &tokenClickID,
					&tokenCoupon, &expiresAt, &usedAt, &clickedAt)
			if err == nil && expiresAt.After(now) && usedAt == nil && clickedAt != nil &&
				clickedAt.After(now.AddDate(0, 0, -windowDays)) {
				tokenValid = true
				tokenClickedAt = clickedAt
			} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}

		// Match by verified registration email.
		var emailLeadID string
		err := tx.QueryRow(ctx, `
			SELECT id::text FROM crm_leads
			WHERE lower(email)=lower($1) AND merged_into_id IS NULL
			ORDER BY created_at LIMIT 1`, email).Scan(&emailLeadID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		status := "attributed"
		matchMethod := "none"
		registrationSource := in.RegistrationSource
		if registrationSource == "" {
			registrationSource = "direct_signup"
		}
		var leadID string
		if tokenValid {
			registrationSource = "email_click"
			var tokenLeadEmail *string
			if tokenLeadID != "" {
				_ = tx.QueryRow(ctx, `SELECT email::text FROM crm_leads WHERE id=$1`, tokenLeadID).Scan(&tokenLeadEmail)
			}
			switch {
			case tokenLeadID == "":
				if emailLeadID != "" {
					leadID = emailLeadID
					matchMethod = "email_match"
				}
			case tokenLeadEmail != nil && strings.TrimSpace(*tokenLeadEmail) != "":
				if strings.EqualFold(strings.TrimSpace(*tokenLeadEmail), email) {
					leadID = tokenLeadID
					matchMethod = "token_email_match"
				} else {
					status = "needs_review"
					matchMethod = "token_email_mismatch"
				}
			default:
				if emailLeadID != "" {
					leadID = emailLeadID
					matchMethod = "email_match"
				} else {
					leadID = tokenLeadID
					matchMethod = "token_only"
				}
			}
		} else if emailLeadID != "" {
			leadID = emailLeadID
			matchMethod = "email_match"
			registrationSource = "lead_email_match"
		} else if unmatchedAction == "create_lead" {
			createdID, err := createLeadFromSignupTx(ctx, tx, email, in.DisplayName, in.BusinessName)
			if err != nil {
				return err
			}
			leadID = createdID
			matchMethod = "created_lead"
			registrationSource = "direct_signup"
		} else {
			status = "unattributed"
		}

		// Do not overwrite a lead already converted to a different tenant.
		if leadID != "" && status == "attributed" {
			var existingTenant *string
			if err := tx.QueryRow(ctx, `SELECT conversion_tenant_id::text FROM crm_leads WHERE id=$1`, leadID).Scan(&existingTenant); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					leadID = ""
				} else {
					return err
				}
			} else if existingTenant != nil && *existingTenant != "" && *existingTenant != in.TenantID {
				status = "needs_review"
				matchMethod = "already_converted_elsewhere"
				leadID = ""
			}
		}

		// Collect touch points within the attribution window for first/last touch.
		var touches []crmTouch
		if leadID != "" {
			rows, err := tx.Query(ctx, `
				SELECT c.id::text, COALESCE(c.campaign_id::text,''), c.email_log_id::text, c.clicked_at
				FROM crm_email_clicks c
				WHERE c.lead_id=$1 AND c.clicked_at >= $2 AND c.clicked_at <= $3
				ORDER BY c.clicked_at ASC LIMIT 100`, leadID, now.AddDate(0, 0, -windowDays), now)
			if err != nil {
				return err
			}
			for rows.Next() {
				var t crmTouch
				if err := rows.Scan(&t.clickID, &t.campaignID, &t.emailLogID, &t.clickedAt); err != nil {
					rows.Close()
					return err
				}
				touches = append(touches, t)
			}
			rows.Close()
		}
		if tokenValid && tokenClickID != "" && tokenClickedAt != nil {
			found := false
			for _, t := range touches {
				if t.clickID == tokenClickID {
					found = true
					break
				}
			}
			if !found {
				touches = append(touches, crmTouch{clickID: tokenClickID, campaignID: tokenCampaignID, emailLogID: tokenEmailLogID, clickedAt: *tokenClickedAt})
			}
		}
		sort.Slice(touches, func(i, j int) bool { return touches[i].clickedAt.Before(touches[j].clickedAt) })
		var firstTouch, lastTouch, attributed *crmTouch
		if len(touches) > 0 {
			firstTouch = &touches[0]
			lastTouch = &touches[len(touches)-1]
			if status == "attributed" && leadID != "" {
				if model == "first_touch" {
					attributed = firstTouch
				} else {
					attributed = lastTouch
				}
			}
		}
		if couponCode == "" {
			couponCode = tokenCoupon
		}

		var attrID string
		err = tx.QueryRow(ctx, `
			INSERT INTO crm_signup_attributions
				(user_id, tenant_id, registered_email, lead_id, token_lead_id, token_id, status, match_method,
				 registration_source, attribution_model, attribution_window_days,
				 first_touch_campaign_id, first_touch_email_log_id, first_touch_click_id, first_touch_clicked_at,
				 last_touch_campaign_id, last_touch_email_log_id, last_touch_click_id, last_touch_clicked_at,
				 attributed_campaign_id, attributed_email_log_id, attributed_click_id, attributed_clicked_at,
				 coupon_code, signup_at)
			VALUES (NULLIF($1,'')::uuid,$2,$3::citext,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,
			        $7,$8,$9,$10,$11,
			        NULLIF($12,'')::uuid,NULLIF($13,'')::uuid,NULLIF($14,'')::uuid,$15,
			        NULLIF($16,'')::uuid,NULLIF($17,'')::uuid,NULLIF($18,'')::uuid,$19,
			        NULLIF($20,'')::uuid,NULLIF($21,'')::uuid,NULLIF($22,'')::uuid,$23,
			        NULLIF($24,''),$25)
			ON CONFLICT DO NOTHING
			RETURNING id::text`,
			in.UserID, in.TenantID, email, leadID, tokenLeadID, tokenID, status, matchMethod,
			registrationSource, model, windowDays,
			touchCampaign(firstTouch), touchEmailLog(firstTouch), touchClick(firstTouch), touchTime(firstTouch),
			touchCampaign(lastTouch), touchEmailLog(lastTouch), touchClick(lastTouch), touchTime(lastTouch),
			touchCampaign(attributed), touchEmailLog(attributed), touchClick(attributed), touchTime(attributed),
			couponCode, now).Scan(&attrID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if tokenID != "" {
			if _, err := tx.Exec(ctx, `UPDATE crm_attribution_tokens SET used_at=$2 WHERE id=$1`, tokenID, now); err != nil {
				return err
			}
		}
		attributedCampaignID := touchCampaign(attributed)

		// Link lead -> tenant and record conversion milestones.
		leadLinked := false
		if status == "attributed" && leadID != "" {
			leadLinked = true
			if err := linkLeadOnSignupTx(ctx, tx, leadID, in.TenantID, attributedCampaignID, couponCode, now); err != nil {
				return err
			}
		}

		// Record signup and trial campaign conversions for attributed campaign.
		if attributedCampaignID != "" && status == "attributed" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO crm_campaign_conversions
					(attribution_id, campaign_id, email_log_id, lead_id, tenant_id, conversion_type, revenue, coupon_code, occurred_at, metadata)
				VALUES ($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,$5,'signup',0,NULLIF($6,''),$7,$8)
				ON CONFLICT (attribution_id, conversion_type) DO NOTHING`,
				attrID, attributedCampaignID, touchEmailLog(attributed), leadID, in.TenantID, couponCode, now,
				stringMustJSON(map[string]any{"match_method": matchMethod})); err != nil {
				return err
			}
			var subStatus string
			_ = tx.QueryRow(ctx, `
				SELECT status FROM subscriptions WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 1`, in.TenantID).Scan(&subStatus)
			if subStatus == "trial" || subStatus == "active" {
				if _, err := tx.Exec(ctx, `
					INSERT INTO crm_campaign_conversions
						(attribution_id, campaign_id, email_log_id, lead_id, tenant_id, conversion_type, revenue, coupon_code, occurred_at, metadata)
					VALUES ($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,$5,'trial',0,NULLIF($6,''),$7,$8)
					ON CONFLICT (attribution_id, conversion_type) DO NOTHING`,
					attrID, attributedCampaignID, touchEmailLog(attributed), leadID, in.TenantID, couponCode, now,
					stringMustJSON(map[string]any{"subscription_status": subStatus})); err != nil {
					return err
				}
			}
		}

		// Coupon applied during signup (application only; never marked paid here).
		if couponCode != "" {
			planCode, billingFreq, price, planFound := tenantPlanPricingTx(ctx, tx, in.TenantID)
			var pricePtr *decimal.Decimal
			if planFound {
				pricePtr = &price
			}
			_, redemptionID, _, applyErr := a.applyCRMCouponTx(ctx, tx, crmCouponApplyInput{
				Code: couponCode, TenantID: in.TenantID, UserID: in.UserID, LeadID: leadID,
				Email: email, PlanCode: planCode, BillingFrequency: billingFreq, Price: pricePtr,
				ApplyTrialExtension: true, Now: now, Source: "signup",
			})
			if applyErr != nil {
				slog.InfoContext(ctx, "signup coupon not applied", "error", applyErr, "tenant", in.TenantID)
			} else if redemptionID != "" && leadLinked {
				// Coupon applied activity already logged; refresh attribution coupon code.
				_, _ = tx.Exec(ctx, `UPDATE crm_signup_attributions SET coupon_code=$2 WHERE id=$1`, attrID, couponCode)
			}
		}
		if leadLinked {
			if _, err := recalculateEngagementScore(ctx, tx, leadID); err != nil {
				return err
			}
		}
		return nil
	})
}

func touchCampaign(t *crmTouch) string {
	if t == nil {
		return ""
	}
	return t.campaignID
}
func touchEmailLog(t *crmTouch) string {
	if t == nil {
		return ""
	}
	return t.emailLogID
}
func touchClick(t *crmTouch) string {
	if t == nil {
		return ""
	}
	return t.clickID
}
func touchTime(t *crmTouch) any {
	if t == nil {
		return nil
	}
	return t.clickedAt
}

func tenantPlanPricingTx(ctx context.Context, tx pgx.Tx, tenantID string) (string, string, decimal.Decimal, bool) {
	var code, interval, priceRaw string
	err := tx.QueryRow(ctx, `
		SELECT pl.code, pl.billing_interval, pl.price::text
		FROM subscriptions s JOIN plans pl ON pl.id=s.plan_id
		WHERE s.tenant_id=$1 ORDER BY s.created_at DESC LIMIT 1`, tenantID).Scan(&code, &interval, &priceRaw)
	if err != nil {
		return "", "", decimal.Zero, false
	}
	price, err := decimal.NewFromString(priceRaw)
	if err != nil {
		price = decimal.Zero
	}
	return code, interval, price, true
}

func createLeadFromSignupTx(ctx context.Context, tx pgx.Tx, email, displayName, businessName string) (string, error) {
	companyName := strings.TrimSpace(businessName)
	if companyName == "" {
		companyName = "Signup " + email
	}
	norm := map[string]any{
		"company_name": companyName, "city": "", "state": "", "country": "",
		"website": "", "business_category": "", "company_size": "", "employee_count": nil,
		"contact_name": displayName, "designation": "", "email": email, "phone": "",
		"phone_normalized": "", "whatsapp": "", "source": "signup", "source_url": "",
		"original_lead_score": nil, "notes": "Created automatically from signup attribution.",
	}
	companyID, err := upsertCompanyTx(ctx, tx, norm, false)
	if err != nil {
		return "", err
	}
	leadNumber, err := nextLeadNumber(ctx, tx)
	if err != nil {
		return "", err
	}
	var leadID string
	err = tx.QueryRow(ctx, `
		INSERT INTO crm_leads
			(lead_number, company_id, contact_name, email, source, notes, status_code)
		VALUES ($1,$2,$3,$4::citext,'signup',$5,'new') RETURNING id::text`,
		leadNumber, companyID, nullableString(displayName), email,
		"Created automatically from signup attribution.").Scan(&leadID)
	if err != nil {
		return "", err
	}
	if err := insertPrimaryContactTx(ctx, tx, companyID, leadID, norm); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO crm_lead_status_history (lead_id, to_status_code, reason)
		VALUES ($1,'new','Created from signup attribution')`, leadID); err != nil {
		return "", err
	}
	return leadID, nil
}

func linkLeadOnSignupTx(ctx context.Context, tx pgx.Tx, leadID, tenantID, campaignID, couponCode string, now time.Time) error {
	var currentStatus string
	if err := tx.QueryRow(ctx, `SELECT status_code FROM crm_leads WHERE id=$1 FOR UPDATE`, leadID).Scan(&currentStatus); err != nil {
		return err
	}
	var planCode, planName, subStatus *string
	var priceRaw *string
	_ = tx.QueryRow(ctx, `
		SELECT pl.code, pl.name, pl.price::text, s.status
		FROM subscriptions s JOIN plans pl ON pl.id=s.plan_id
		WHERE s.tenant_id=$1 ORDER BY s.created_at DESC LIMIT 1`, tenantID).
		Scan(&planCode, &planName, &priceRaw, &subStatus)
	var campaignName string
	if campaignID != "" {
		_ = tx.QueryRow(ctx, `SELECT name FROM crm_campaigns WHERE id=$1`, campaignID).Scan(&campaignName)
	}
	acquisition := "direct_signup"
	if campaignID != "" {
		acquisition = "email_campaign:" + campaignName
	}
	trialStarted := subStatus != nil && (*subStatus == "trial" || *subStatus == "active")
	if _, err := tx.Exec(ctx, `
		UPDATE crm_leads SET
			status_code='converted', converted_at=COALESCE(converted_at,$2),
			conversion_tenant_id=COALESCE(conversion_tenant_id,$3::uuid),
			conversion_plan_code=COALESCE(conversion_plan_code,$4),
			conversion_plan_name=COALESCE(conversion_plan_name,$5),
			payment_status=COALESCE(payment_status,'pending'),
			acquisition_source=COALESCE(acquisition_source,$6),
			milestones = milestones
				|| jsonb_build_object('account_created', COALESCE(milestones->>'account_created', to_char($2 AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')))
				|| CASE WHEN $7::boolean THEN jsonb_build_object('trial_started', COALESCE(milestones->>'trial_started', to_char($2 AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'))) ELSE '{}'::jsonb END,
			updated_at=now()
		WHERE id=$1`, leadID, now, tenantID, planCode, planName, acquisition, trialStarted); err != nil {
		return err
	}
	if currentStatus != "converted" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO crm_lead_status_history (lead_id, from_status_code, to_status_code, reason, changed_at)
			VALUES ($1,$2,'converted','Signup completed'||CASE WHEN $4<>'' THEN ' via campaign' ELSE '' END,$3)`,
			leadID, currentStatus, now, campaignID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO crm_conversions
			(lead_id, tenant_id, plan_code, plan_name, subscription_value, payment_status, acquisition_source, converted_at, notes)
		VALUES ($1,$2,$3,$4,NULL,'pending',$5,$6,'Signup attribution')
		ON CONFLICT (lead_id) DO UPDATE SET
			plan_code=COALESCE(crm_conversions.plan_code, EXCLUDED.plan_code),
			plan_name=COALESCE(crm_conversions.plan_name, EXCLUDED.plan_name),
			acquisition_source=COALESCE(crm_conversions.acquisition_source, EXCLUDED.acquisition_source)`,
		leadID, tenantID, planCode, planName, acquisition, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE crm_campaign_recipients SET status='stopped', stop_reason='signup', updated_at=now()
		WHERE lead_id=$1 AND status IN ('active','pending','paused')`, leadID); err != nil {
		return err
	}
	if err := crmLogActivity(ctx, tx, leadID, "signup", "Signup completed",
		"Tenant created from signup"+map[bool]string{true: " attributed to email campaign", false: ""}[campaignID != ""],
		map[string]any{"tenant_id": tenantID, "campaign_id": campaignID, "coupon_code": couponCode}, nil); err != nil {
		return err
	}
	return crmLogActivity(ctx, tx, leadID, "conversion", "Account created (Sewio tenant linked)",
		"", map[string]any{"tenant_id": tenantID, "campaign_id": campaignID, "plan_code": pointerString(planCode)}, nil)
}

// reconcileAttributionLink manually links an attribution (needs_review /
// unattributed) to a CRM lead, preserving history.
func (a *API) reconcileAttributionLink(ctx context.Context, tx pgx.Tx, attributionID, leadID, actorID string, now time.Time) error {
	var tenantID, email, couponCode, campaignID, emailLogID string
	var currentLead *string
	var status string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(tenant_id::text,''), registered_email::text, COALESCE(coupon_code,''),
		       COALESCE(attributed_campaign_id::text,''), COALESCE(attributed_email_log_id::text,''),
		       lead_id::text, status
		FROM crm_signup_attributions WHERE id=$1 FOR UPDATE`, attributionID).
		Scan(&tenantID, &email, &couponCode, &campaignID, &emailLogID, &currentLead, &status); err != nil {
		return err
	}
	var existingTenant *string
	if err := tx.QueryRow(ctx, `SELECT conversion_tenant_id::text FROM crm_leads WHERE id=$1 FOR UPDATE`, leadID).Scan(&existingTenant); err != nil {
		return err
	}
	if existingTenant != nil && *existingTenant != "" && *existingTenant != tenantID {
		return invalid("lead_id", "LEAD_ALREADY_CONVERTED", "Lead is already linked to another tenant.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE crm_signup_attributions SET lead_id=$2, status='manual', match_method='manual_reconcile'
		WHERE id=$1`, attributionID, leadID); err != nil {
		return err
	}
	if tenantID != "" {
		if err := linkLeadOnSignupTx(ctx, tx, leadID, tenantID, campaignID, couponCode, now); err != nil {
			return err
		}
		// Attach contact email if lead had none.
		_, _ = tx.Exec(ctx, `UPDATE crm_leads SET email=COALESCE(email, $2::citext) WHERE id=$1`, leadID, email)
		if campaignID != "" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO crm_campaign_conversions
					(attribution_id, campaign_id, email_log_id, lead_id, tenant_id, conversion_type, revenue, coupon_code, occurred_at, metadata)
				VALUES ($1,$2,NULLIF($3,'')::uuid,$4,$5,'signup',0,NULLIF($6,''),$7,$8)
				ON CONFLICT (attribution_id, conversion_type) DO NOTHING`,
				attributionID, campaignID, emailLogID, leadID, tenantID, couponCode, now,
				stringMustJSON(map[string]any{"match_method": "manual_reconcile"})); err != nil {
				return err
			}
		}
		// Link any existing coupon redemptions for the tenant.
		_, _ = tx.Exec(ctx, `UPDATE crm_coupon_redemptions SET lead_id=COALESCE(lead_id,$2) WHERE tenant_id=$1`, tenantID, leadID)
	}
	_, _ = recalculateEngagementScore(ctx, tx, leadID)
	_ = actorID
	return nil
}

// handleCRMListAttributions lists signup attributions for reconciliation and
// reporting.
func (a *API) handleCRMListAttributions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT sa.id::text AS id, sa.registered_email::text AS registered_email, sa.tenant_id::text AS tenant_id,
		       t.display_name AS tenant_name, sa.lead_id::text AS lead_id, l.lead_number,
		       sa.token_lead_id::text AS token_lead_id, sa.status, sa.match_method, sa.registration_source,
		       sa.attribution_model, sa.attribution_window_days, sa.coupon_code,
		       sa.attributed_campaign_id::text AS attributed_campaign_id, c.name AS attributed_campaign_name,
		       sa.attributed_email_log_id::text AS attributed_email_log_id, sa.attributed_clicked_at,
		       sa.first_touch_campaign_id::text AS first_touch_campaign_id,
		       sa.last_touch_campaign_id::text AS last_touch_campaign_id,
		       sa.signup_at, sa.created_at
		FROM crm_signup_attributions sa
		LEFT JOIN tenants t ON t.id=sa.tenant_id
		LEFT JOIN crm_leads l ON l.id=sa.lead_id
		LEFT JOIN crm_campaigns c ON c.id=sa.attributed_campaign_id
		WHERE ($1 = '' OR sa.status=$1)
		ORDER BY sa.created_at DESC LIMIT 300`, status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handleCRMReconcileAttribution(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		LeadID string `json:"lead_id"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if strings.TrimSpace(req.LeadID) == "" || !validUUIDOrEmpty(req.LeadID) {
		a.fail(w, r, invalid("lead_id", "REQUIRED", "Choose a CRM lead to link this attribution to."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := a.reconcileAttributionLink(r.Context(), tx, id, req.LeadID, p.User.ID, time.Now()); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.attribution_reconciled", "crm_signup_attribution", id, nil,
			map[string]any{"lead_id": req.LeadID}, req.Reason)
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := queryOneMap(r.Context(), a.pool, `
		SELECT id::text AS id, lead_id::text AS lead_id, status, match_method, registration_source, tenant_id::text AS tenant_id
		FROM crm_signup_attributions WHERE id=$1`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, row, nil)
}

// syncConversionAttributionTx links a CRM conversion with any signup
// attribution for the lead/tenant, recording a payment campaign conversion and
// attributed revenue when payment is confirmed.
func syncConversionAttributionTx(ctx context.Context, tx pgx.Tx, leadID, tenantID string, subscriptionValue *float64, paymentStatus, planCode string, now time.Time) error {
	paid := paymentStatus == "paid" || paymentStatus == "received" || paymentStatus == "succeeded"
	if !paid || tenantID == "" {
		return nil
	}
	var attributionID, campaignID, emailLogID string
	err := tx.QueryRow(ctx, `
		SELECT id::text, COALESCE(attributed_campaign_id::text,''), COALESCE(attributed_email_log_id::text,'')
		FROM crm_signup_attributions
		WHERE (lead_id=$1 OR tenant_id=$2) AND status IN ('attributed','manual')
		ORDER BY created_at DESC LIMIT 1`, leadID, tenantID).Scan(&attributionID, &campaignID, &emailLogID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if campaignID == "" {
		return nil
	}
	revenue := 0.0
	if subscriptionValue != nil && *subscriptionValue > 0 {
		revenue = *subscriptionValue
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO crm_campaign_conversions
			(attribution_id, campaign_id, email_log_id, lead_id, tenant_id, conversion_type, revenue, occurred_at, metadata)
		VALUES ($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,$5,'payment',$6,$7,$8)
		ON CONFLICT (attribution_id, conversion_type) DO UPDATE SET
			revenue=CASE WHEN $6::numeric > 0 THEN $6::numeric ELSE crm_campaign_conversions.revenue END,
			occurred_at=EXCLUDED.occurred_at,
			metadata=crm_campaign_conversions.metadata || EXCLUDED.metadata`,
		attributionID, campaignID, emailLogID, leadID, tenantID, revenue, now,
		stringMustJSON(map[string]any{"payment_status": paymentStatus, "plan_code": planCode, "source": "crm_conversion"}))
	return err
}

// recordAttributedTenantPaymentTx records a completed subscription payment for
// an attributed signup tenant even when no CRM coupon was used, converting the
// linked lead and updating campaign revenue.
func (a *API) recordAttributedTenantPaymentTx(ctx context.Context, tx pgx.Tx, tenantID, subscriptionID string, amount decimal.Decimal, couponCode string, now time.Time) error {
	var attributionID, campaignID, emailLogID, leadID string
	err := tx.QueryRow(ctx, `
		SELECT id::text, COALESCE(attributed_campaign_id::text,''), COALESCE(attributed_email_log_id::text,''),
		       COALESCE(lead_id::text,'')
		FROM crm_signup_attributions
		WHERE tenant_id=$1 AND status IN ('attributed','manual')
		LIMIT 1`, tenantID).Scan(&attributionID, &campaignID, &emailLogID, &leadID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if campaignID != "" {
		if err := upsertCampaignPaymentConversionTx(ctx, tx, tenantID, leadID, "", couponCode, amount, now, subscriptionID); err != nil {
			return err
		}
	}
	if leadID != "" {
		if err := a.convertLeadFromPaymentTx(ctx, tx, leadID, tenantID, couponCode, amount, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE crm_leads SET subscription_value=COALESCE(NULLIF(subscription_value,0), $2::numeric) WHERE id=$1`,
			leadID, amount.StringFixed(2)); err != nil {
			return err
		}
		if _, err := recalculateEngagementScore(ctx, tx, leadID); err != nil {
			return err
		}
	}
	_ = attributionID
	_ = emailLogID
	return nil
}
