package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/config"
	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/notify"
)

func emailSenderFromConfig(cfg config.Config) notify.Sender {
	switch {
	case cfg.MailjetEnabled():
		m := notify.NewMailjet(cfg.MailjetAPIKey, cfg.MailjetAPISecret, cfg.MailjetFromEmail, cfg.MailjetFromName, cfg.MailjetSandbox)
		if cfg.MailjetEndpoint != "" {
			m.Endpoint = cfg.MailjetEndpoint
		}
		return m
	case cfg.SMTPHost != "" && cfg.SMTPFrom != "":
		return &notify.EmailSMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort, User: cfg.SMTPUser, Pass: cfg.SMTPPass, From: cfg.SMTPFrom}
	}
	return nil
}

func (a *API) handleCRMListEmailTemplates(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT id::text AS id, key, name, category, subject, body, active, is_system, created_at, updated_at
		FROM crm_email_templates ORDER BY is_system DESC, category, name`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handleCRMCreateEmailTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		Key      string `json:"key"`
		Name     string `json:"name"`
		Category string `json:"category"`
		Subject  string `json:"subject"`
		Body     string `json:"body"`
		Active   *bool  `json:"active"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Key = strings.ToLower(strings.TrimSpace(req.Key))
	if req.Key == "" {
		req.Key = strings.ReplaceAll(crm.NormalizeName(req.Name), " ", "_")
	}
	if req.Name == "" || req.Key == "" || strings.TrimSpace(req.Subject) == "" || strings.TrimSpace(req.Body) == "" {
		a.fail(w, r, invalid("name", "REQUIRED", "Key, name, subject and body are required."))
		return
	}
	for _, c := range req.Key {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			a.fail(w, r, invalid("key", "INVALID", "Template key can contain lowercase letters, numbers, underscores and hyphens."))
			return
		}
	}
	if req.Category == "" {
		req.Category = "general"
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	var id string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO crm_email_templates (key, name, category, subject, body, active, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id::text`,
			req.Key, req.Name, req.Category, strings.TrimSpace(req.Subject), req.Body, active, p.User.ID).Scan(&id); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.email_template_created", "crm_email_template", id, nil, req, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := queryOneMap(r.Context(), a.pool, `
		SELECT id::text AS id, key, name, category, subject, body, active, is_system, created_at, updated_at
		FROM crm_email_templates WHERE id=$1`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, row, nil)
}

func (a *API) handleCRMUpdateEmailTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Name     *string `json:"name"`
		Category *string `json:"category"`
		Subject  *string `json:"subject"`
		Body     *string `json:"body"`
		Active   *bool   `json:"active"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Subject != nil && strings.TrimSpace(*req.Subject) == "" {
		a.fail(w, r, invalid("subject", "REQUIRED", "Subject cannot be empty."))
		return
	}
	if req.Body != nil && strings.TrimSpace(*req.Body) == "" {
		a.fail(w, r, invalid("body", "REQUIRED", "Body cannot be empty."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		before, err := queryOneMap(r.Context(), tx, `
			SELECT id::text AS id, key, name, category, subject, body, active, is_system
			FROM crm_email_templates WHERE id=$1 FOR UPDATE`, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_email_templates SET
				name=COALESCE(NULLIF($2,''), name), category=COALESCE(NULLIF($3,''), category),
				subject=COALESCE($4, subject), body=COALESCE($5, body),
				active=COALESCE($6, active), updated_at=now()
			WHERE id=$1`,
			id, strings.TrimSpace(valueOrEmpty(req.Name)), strings.TrimSpace(valueOrEmpty(req.Category)),
			req.Subject, req.Body, req.Active); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.email_template_updated", "crm_email_template", id, before, req, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	row, err := queryOneMap(r.Context(), a.pool, `
		SELECT id::text AS id, key, name, category, subject, body, active, is_system, created_at, updated_at
		FROM crm_email_templates WHERE id=$1`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, row, nil)
}

func (a *API) handleCRMDeleteEmailTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var system bool
	var key string
	if err := a.pool.QueryRow(r.Context(), `SELECT is_system, key FROM crm_email_templates WHERE id=$1`, id).Scan(&system, &key); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if system {
		writeError(w, r, http.StatusConflict, "SYSTEM_TEMPLATE", "System templates can be deactivated but not deleted.")
		return
	}
	var referenced bool
	_ = a.pool.QueryRow(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM crm_campaigns c, jsonb_array_elements(c.steps) s
		              WHERE c.status IN ('active','paused') AND s->>'template_key'=$1)`, key).Scan(&referenced)
	if referenced {
		writeError(w, r, http.StatusConflict, "TEMPLATE_IN_USE", "Template is used by an active or paused campaign.")
		return
	}
	if _, err := a.pool.Exec(r.Context(), `DELETE FROM crm_email_templates WHERE id=$1`, id); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = crmAudit(r.Context(), a.pool, p, "crm.email_template_deleted", "crm_email_template", id, map[string]any{"key": key}, nil, "")
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) crmTemplateVars(ctx context.Context, leadID string, overrides map[string]string, sample bool) (map[string]string, error) {
	settings, _ := loadCRMSettings(ctx, a.pool)
	vars := map[string]string{
		"company_name":          "",
		"contact_name":          "",
		"sewio_website":         settingString(settings, "sewio_website", a.cfg.FrontendURL),
		"offer_name":            "",
		"offered_price":         "",
		"demo_date":             "",
		"trial_expiry_date":     "",
		"sales_contact":         "Sewio Sales Team",
		"coupon_code":           "",
		"coupon_discount":       "",
		"coupon_expiry":         "",
		"coupon_campaign":       "",
		"coupon_redemption_url": "",
	}
	if sample {
		vars["company_name"] = "ABC Garments"
		vars["contact_name"] = "Contact Name"
		vars["offer_name"] = "Growth Launch Offer"
		vars["offered_price"] = "INR 3,499 / month"
		vars["demo_date"] = time.Now().AddDate(0, 0, 3).Format("02 Jan 2006 11:00")
		vars["trial_expiry_date"] = time.Now().AddDate(0, 0, 14).Format("02 Jan 2006")
		vars["coupon_code"] = "SEWIO20"
		vars["coupon_discount"] = "20% off"
		vars["coupon_expiry"] = time.Now().AddDate(0, 0, 30).Format("02 Jan 2006")
		vars["coupon_campaign"] = "Launch Offer"
		vars["coupon_redemption_url"] = a.cfg.FrontendURL + "/?signup=1&coupon=SEWIO20"
	}
	if leadID != "" {
		var companyName, contactName string
		var assignedName *string
		var discoveryRaw []byte
		var offerName, offeredPrice *string
		var meetingDate *time.Time
		err := a.pool.QueryRow(ctx, `
			SELECT c.name, COALESCE(l.contact_name,''), u.display_name, l.discovery
			FROM crm_leads l JOIN crm_companies c ON c.id=l.company_id
			LEFT JOIN users u ON u.id=l.assigned_to
			WHERE l.id=$1`, leadID).Scan(&companyName, &contactName, &assignedName, &discoveryRaw)
		if err != nil {
			return nil, err
		}
		vars["company_name"] = companyName
		vars["contact_name"] = contactName
		if assignedName != nil && strings.TrimSpace(*assignedName) != "" {
			vars["sales_contact"] = *assignedName
		}
		_ = a.pool.QueryRow(ctx, `
			SELECT offer_name, offered_price::text FROM crm_offers WHERE lead_id=$1 ORDER BY created_at DESC LIMIT 1`, leadID).
			Scan(&offerName, &offeredPrice)
		if offerName != nil {
			vars["offer_name"] = *offerName
		}
		if offeredPrice != nil {
			vars["offered_price"] = *offeredPrice
		}
		_ = a.pool.QueryRow(ctx, `
			SELECT meeting_date FROM crm_meetings WHERE lead_id=$1 AND status='scheduled' AND meeting_date >= CURRENT_DATE
			ORDER BY meeting_date, start_time LIMIT 1`, leadID).Scan(&meetingDate)
		if meetingDate != nil {
			vars["demo_date"] = meetingDate.Format("2 Jan 2006")
		}
		var discovery map[string]any
		_ = json.Unmarshal(discoveryRaw, &discovery)
		if v := crm.StringValue(discovery["trial_expiry_date"]); v != "" {
			vars["trial_expiry_date"] = v
		}
	}
	for k, v := range overrides {
		vars[k] = v
	}
	return vars, nil
}

// applyCouponVars resolves coupon email variables for preview/test. For unique
// coupons with a real lead it uses the lead's existing assignment; previews
// without an assignment show a clearly marked sample code without persisting it.
func (a *API) applyCouponVars(ctx context.Context, vars map[string]string, leadID, couponCampaignID string, sample bool) error {
	couponCampaignID = strings.TrimSpace(couponCampaignID)
	if couponCampaignID == "" {
		return nil
	}
	var name, mode, discountType string
	var discountValue float64
	var expiresAt *time.Time
	var prefix string
	if err := a.pool.QueryRow(ctx, `
		SELECT name, mode, discount_type, discount_value::float8, expires_at, COALESCE(code_prefix,'')
		FROM crm_coupon_campaigns WHERE id=$1`, couponCampaignID).
		Scan(&name, &mode, &discountType, &discountValue, &expiresAt, &prefix); err != nil {
		return invalid("coupon_campaign_id", "NOT_FOUND", "Coupon campaign does not exist.")
	}
	code := ""
	if mode == "shared" {
		_ = a.pool.QueryRow(ctx, `
			SELECT code FROM crm_coupons WHERE coupon_campaign_id=$1 AND mode='shared'
			ORDER BY created_at LIMIT 1`, couponCampaignID).Scan(&code)
	} else if leadID != "" {
		_ = a.pool.QueryRow(ctx, `
			SELECT c.code FROM crm_coupons c
			WHERE c.coupon_campaign_id=$1 AND c.mode='unique' AND c.lead_id=$2
			ORDER BY c.created_at DESC LIMIT 1`, couponCampaignID, leadID).Scan(&code)
	}
	if code == "" {
		if !sample {
			return invalid("coupon_code", "COUPON_NOT_ASSIGNED", "This lead has no assigned coupon yet for the selected coupon campaign. Generate/assign coupons first.")
		}
		code = crm.GenerateCouponCode(prefix, 5)
	}
	vars["coupon_code"] = code
	vars["coupon_discount"] = crm.FormatCouponDiscount(discountType, discountValue)
	vars["coupon_campaign"] = name
	vars["coupon_expiry"] = ""
	if expiresAt != nil {
		vars["coupon_expiry"] = expiresAt.Format("02 Jan 2006")
	}
	vars["coupon_redemption_url"] = a.cfg.FrontendURL + "/?signup=1&coupon=" + url.QueryEscape(code)
	return nil
}

func (a *API) handleCRMPreviewEmailTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		LeadID           string            `json:"lead_id"`
		CouponCampaignID string            `json:"coupon_campaign_id"`
		Variables        map[string]string `json:"variables"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var subject, body, key string
	if err := a.pool.QueryRow(r.Context(), `SELECT subject, body, key FROM crm_email_templates WHERE id=$1`, id).
		Scan(&subject, &body, &key); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if req.LeadID != "" && !validUUIDOrEmpty(req.LeadID) {
		a.fail(w, r, invalid("lead_id", "INVALID", "Lead is invalid."))
		return
	}
	sample := req.LeadID == ""
	vars, err := a.crmTemplateVars(r.Context(), req.LeadID, req.Variables, sample)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.applyCouponVars(r.Context(), vars, req.LeadID, req.CouponCampaignID, sample); err != nil {
		a.fail(w, r, err)
		return
	}
	renderedSubject := crm.RenderTemplate(subject, vars)
	renderedBody := crm.RenderTemplate(body, vars)
	writeData(w, http.StatusOK, map[string]any{
		"template_key": key, "subject": renderedSubject, "body": renderedBody,
		"body_with_footer": crm.UnsubscribeFooter(renderedBody, "{unsubscribe_url}"),
		"variables":        vars, "supported_variables": crm.TemplateVariablesFromListing(),
	}, nil)
}

func (a *API) handleCRMTestEmailTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		To               string            `json:"to"`
		LeadID           string            `json:"lead_id"`
		CouponCampaignID string            `json:"coupon_campaign_id"`
		Variables        map[string]string `json:"variables"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.To = crm.NormalizeEmail(req.To)
	if !crm.ValidEmail(req.To) {
		a.fail(w, r, invalid("to", "INVALID", "Enter a valid recipient email address for the test."))
		return
	}
	if req.LeadID != "" && !validUUIDOrEmpty(req.LeadID) {
		a.fail(w, r, invalid("lead_id", "INVALID", "Lead is invalid."))
		return
	}
	var subject, body, key, templateID string
	if err := a.pool.QueryRow(r.Context(), `SELECT id::text, subject, body, key FROM crm_email_templates WHERE id=$1`, id).
		Scan(&templateID, &subject, &body, &key); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	sample := req.LeadID == "" && req.CouponCampaignID == ""
	vars, err := a.crmTemplateVars(r.Context(), req.LeadID, req.Variables, sample)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.applyCouponVars(r.Context(), vars, req.LeadID, req.CouponCampaignID, req.LeadID == ""); err != nil {
		a.fail(w, r, err)
		return
	}
	renderedSubject := "[TEST] " + crm.RenderTemplate(subject, vars)
	renderedBody := crm.RenderTemplate(body, vars)
	idempotencyKey := "test:" + templateID + ":" + crm.RandomToken(12)
	var logID string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO crm_email_logs (lead_id, template_id, template_key, to_email, subject, body, status, idempotency_key, attempt_count, scheduled_for)
		VALUES (NULLIF($1,'')::uuid, $2, $3, $4::citext, $5, $6, 'queued', $7, 1, now()) RETURNING id::text`,
		req.LeadID, templateID, key, req.To, renderedSubject, renderedBody, idempotencyKey).Scan(&logID); err != nil {
		a.fail(w, r, err)
		return
	}
	sender := emailSenderFromConfig(a.cfg)
	var providerID string
	if sender == nil {
		errMsg := "provider_not_configured"
		_, _ = a.pool.Exec(r.Context(), `UPDATE crm_email_logs SET status='failed', last_error=$2 WHERE id=$1`, logID, errMsg)
		writeError(w, r, http.StatusServiceUnavailable, "EMAIL_NOT_CONFIGURED", "No email provider is configured. Set Mailjet or SMTP environment variables first.")
		return
	}
	providerID, err = sender.Send(r.Context(), notify.Message{To: req.To, Subject: renderedSubject, Body: renderedBody, Reference: idempotencyKey})
	if err != nil {
		_, _ = a.pool.Exec(r.Context(), `UPDATE crm_email_logs SET status='failed', last_error=$2 WHERE id=$1`, logID, crm.Truncate(err.Error(), 500))
		a.fail(w, r, invalid("email", "TEST_FAILED", "Test email could not be sent: "+crm.Truncate(err.Error(), 200)))
		return
	}
	_, _ = a.pool.Exec(r.Context(), `
		UPDATE crm_email_logs SET status='sent', provider=$2, provider_message_id=$3, sent_at=now() WHERE id=$1`,
		logID, sender.Channel(), providerID)
	_ = crmAudit(r.Context(), a.pool, p, "crm.email_template_tested", "crm_email_template", templateID, nil,
		map[string]any{"to": req.To, "log_id": logID}, "")
	writeData(w, http.StatusOK, map[string]any{"status": "sent", "to": req.To, "log_id": logID, "subject": renderedSubject}, nil)
}

// ---------------------------------------------------------------------------
// Campaigns
// ---------------------------------------------------------------------------

type campaignInput struct {
	Name                 string             `json:"name"`
	Description          string             `json:"description"`
	Timezone             string             `json:"timezone"`
	DailyLimit           *int               `json:"daily_limit"`
	QuietHoursStart      *int               `json:"quiet_hours_start"`
	QuietHoursEnd        *int               `json:"quiet_hours_end"`
	Steps                []crm.SequenceStep `json:"steps"`
	LeadIDs              []string           `json:"lead_ids"`
	AudienceFilter       map[string]any     `json:"audience_filter"`
	CouponCampaignID     *string            `json:"coupon_campaign_id"`
	OpenTrackingEnabled  *bool              `json:"open_tracking_enabled"`
	ClickTrackingEnabled *bool              `json:"click_tracking_enabled"`
}

func boolValueOr(v *bool, fallback bool) bool {
	if v == nil {
		return fallback
	}
	return *v
}

func validateStepsTx(ctx context.Context, q crmQuerier, steps []crm.SequenceStep, requireActive bool) ([]crm.SequenceStep, error) {
	if len(steps) == 0 {
		return nil, invalid("steps", "REQUIRED", "At least one sequence step is required.")
	}
	seen := map[int]bool{}
	for _, s := range steps {
		if s.StepNo <= 0 || s.DayOffset < 0 || strings.TrimSpace(s.TemplateKey) == "" {
			return nil, invalid("steps", "INVALID", "Each step needs step_no, day_offset and template_key.")
		}
		if seen[s.StepNo] {
			return nil, invalid("steps", "DUPLICATE_STEP", "Step numbers must be unique.")
		}
		seen[s.StepNo] = true
		var exists, active bool
		err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM crm_email_templates WHERE key=$1), COALESCE((SELECT active FROM crm_email_templates WHERE key=$1), FALSE)`, s.TemplateKey).Scan(&exists, &active)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, invalid("steps", "UNKNOWN_TEMPLATE", "Template "+s.TemplateKey+" does not exist.")
		}
		if requireActive && !active {
			return nil, invalid("steps", "INACTIVE_TEMPLATE", "Template "+s.TemplateKey+" is inactive.")
		}
	}
	return steps, nil
}

func (a *API) handleCRMListCampaigns(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT c.id::text AS id, c.name, c.description, c.status, c.timezone, c.daily_limit,
		       c.quiet_hours_start, c.quiet_hours_end, c.steps, c.audience_filter,
		       c.coupon_campaign_id::text AS coupon_campaign_id, cc.name AS coupon_campaign_name,
		       c.open_tracking_enabled, c.click_tracking_enabled,
		       c.approved_by::text AS approved_by, c.approved_at, c.activated_by::text AS activated_by,
		       c.activated_at, c.created_at, c.updated_at, c.cancelled_at,
		       (SELECT count(*) FROM crm_campaign_recipients r WHERE r.campaign_id=c.id) AS recipient_count,
		       (SELECT count(*) FROM crm_campaign_recipients r WHERE r.campaign_id=c.id AND r.status='active') AS active_count,
		       (SELECT count(*) FROM crm_campaign_recipients r WHERE r.campaign_id=c.id AND r.status='completed') AS completed_count,
		       (SELECT count(*) FROM crm_email_logs l WHERE l.campaign_id=c.id AND l.status='sent') AS sent_count
		FROM crm_campaigns c
		LEFT JOIN crm_coupon_campaigns cc ON cc.id=c.coupon_campaign_id
		ORDER BY c.created_at DESC LIMIT 200`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) resolveAudienceLeadIDs(ctx context.Context, q crmQuerier, filter map[string]any) ([]string, error) {
	f := leadFilter{}
	if v := crm.StringValue(filter["city"]); v != "" {
		f.City = v
	}
	if v := crm.StringValue(filter["state"]); v != "" {
		f.State = v
	}
	if v := crm.StringValue(filter["business_category"]); v != "" {
		f.Category = v
	}
	if v := crm.StringValue(filter["status"]); v != "" {
		f.Status = v
	}
	if v := crm.StringValue(filter["qualification"]); v != "" {
		f.Qualification = v
	}
	if v := crm.StringValue(filter["source"]); v != "" {
		f.Source = v
	}
	if v := crm.StringValue(filter["status_code"]); v != "" {
		f.Status = v
	}
	if v, ok := filter["min_score"]; ok {
		n := asIntFromAny(v)
		f.MinScore = &n
	}
	if v, ok := filter["max_score"]; ok {
		n := asIntFromAny(v)
		f.MaxScore = &n
	}
	where, args := leadWhere(f, 1)
	rows, err := q.Query(ctx, `
		SELECT l.id::text FROM crm_leads l JOIN crm_companies c ON c.id=l.company_id
		JOIN crm_pipeline_stages s ON s.code=l.status_code
		WHERE `+where+` AND l.email IS NOT NULL AND NOT l.email_opt_out AND NOT l.email_bounced
		  AND NOT (l.status_code IN ('converted','not_interested','lost'))
		ORDER BY l.current_lead_score DESC, l.created_at LIMIT 5000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func asIntFromAny(v any) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case string:
		n, _ := strconv.Atoi(t)
		return n
	}
	return asInt(v)
}

func (a *API) handleCRMCreateCampaign(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var in campaignInput
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		a.fail(w, r, invalid("name", "REQUIRED", "Campaign name is required."))
		return
	}
	settings, _ := loadCRMSettings(r.Context(), a.pool)
	if in.Timezone == "" {
		in.Timezone = settingString(settings, "timezone", crm.DefaultTimezone)
	}
	if _, err := crm.ValidTimezone(in.Timezone); err != nil {
		a.fail(w, r, invalid("timezone", "INVALID", "Use an IANA timezone such as Asia/Kolkata."))
		return
	}
	dailyLimit := settingInt(settings, "daily_send_limit", 200)
	if in.DailyLimit != nil {
		dailyLimit = *in.DailyLimit
	}
	if dailyLimit < 1 || dailyLimit > 100000 {
		a.fail(w, r, invalid("daily_limit", "INVALID", "Daily limit must be between 1 and 100000."))
		return
	}
	quietStart := settingInt(settings, "quiet_hours_start", 20)
	quietEnd := settingInt(settings, "quiet_hours_end", 8)
	if in.QuietHoursStart != nil {
		quietStart = *in.QuietHoursStart
	}
	if in.QuietHoursEnd != nil {
		quietEnd = *in.QuietHoursEnd
	}
	if quietStart < 0 || quietStart > 23 || quietEnd < 0 || quietEnd > 23 {
		a.fail(w, r, invalid("quiet_hours_start", "INVALID", "Quiet hours must be between 0 and 23."))
		return
	}
	if len(in.Steps) == 0 {
		if rawSteps, ok := settings["default_sequence"]; ok {
			steps, ok := parseSequenceSteps(rawSteps)
			if !ok {
				a.fail(w, r, invalid("steps", "INVALID", "Default sequence setting is invalid."))
				return
			}
			in.Steps = steps
		}
	}
	steps, err := validateStepsTx(r.Context(), a.pool, in.Steps, false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	couponCampaignID := strings.TrimSpace(valueOrEmpty(in.CouponCampaignID))
	if couponCampaignID != "" {
		if !validUUIDOrEmpty(couponCampaignID) {
			a.fail(w, r, invalid("coupon_campaign_id", "INVALID", "Coupon campaign id is invalid."))
			return
		}
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM crm_coupon_campaigns WHERE id=$1)`, couponCampaignID).Scan(&exists); err != nil {
			a.fail(w, r, err)
			return
		}
		if !exists {
			a.fail(w, r, invalid("coupon_campaign_id", "NOT_FOUND", "Coupon campaign does not exist."))
			return
		}
	}
	stepsJSON, _ := json.Marshal(steps)
	audienceJSON, _ := json.Marshal(in.AudienceFilter)
	if in.AudienceFilter == nil {
		audienceJSON = []byte("{}")
	}
	var campaignID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO crm_campaigns
				(name, description, timezone, daily_limit, quiet_hours_start, quiet_hours_end, steps, audience_filter,
				 coupon_campaign_id, open_tracking_enabled, click_tracking_enabled, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,NULLIF($9,'')::uuid,$10,$11,$12) RETURNING id::text`,
			in.Name, nullableString(in.Description), in.Timezone, dailyLimit, quietStart, quietEnd,
			string(stepsJSON), string(audienceJSON), couponCampaignID,
			boolValueOr(in.OpenTrackingEnabled, true), boolValueOr(in.ClickTrackingEnabled, true), p.User.ID).Scan(&campaignID); err != nil {
			return err
		}
		leadIDs := in.LeadIDs
		if len(leadIDs) == 0 && len(in.AudienceFilter) > 0 {
			leadIDs, err = a.resolveAudienceLeadIDs(r.Context(), tx, in.AudienceFilter)
			if err != nil {
				return err
			}
		}
		added := 0
		for _, leadID := range leadIDs {
			if !validUUIDOrEmpty(leadID) || leadID == "" {
				return invalid("lead_ids", "INVALID", "Lead id is invalid.")
			}
			tag, err := tx.Exec(r.Context(), `
				INSERT INTO crm_campaign_recipients (campaign_id, lead_id, status)
				SELECT $1, l.id, 'pending' FROM crm_leads l
				WHERE l.id=$2 AND l.merged_into_id IS NULL
				ON CONFLICT (campaign_id, lead_id) DO NOTHING`, campaignID, leadID)
			if err != nil {
				return err
			}
			added += int(tag.RowsAffected())
		}
		return crmAudit(r.Context(), tx, p, "crm.campaign_created", "crm_campaign", campaignID, nil,
			map[string]any{"name": in.Name, "recipients_added": added, "steps": steps, "status": "draft"},
			"Campaign created as draft; importing or creating a campaign never sends email until explicit activation.")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	data, err := a.loadCRMCampaign(r.Context(), campaignID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, data, nil)
}

func (a *API) loadCRMCampaign(ctx context.Context, id string) (map[string]any, error) {
	campaign, err := queryOneMap(ctx, a.pool, `
		SELECT c.id::text AS id, c.name, c.description, c.status, c.timezone, c.daily_limit,
		       c.quiet_hours_start, c.quiet_hours_end, c.steps, c.audience_filter,
		       c.coupon_campaign_id::text AS coupon_campaign_id, cc.name AS coupon_campaign_name,
		       c.open_tracking_enabled, c.click_tracking_enabled,
		       c.approved_by::text AS approved_by, c.approved_at, c.activated_by::text AS activated_by,
		       c.activated_at, c.created_by::text AS created_by, c.created_at, c.updated_at, c.cancelled_at
		FROM crm_campaigns c
		LEFT JOIN crm_coupon_campaigns cc ON cc.id=c.coupon_campaign_id
		WHERE c.id=$1`, id)
	if err != nil {
		return nil, err
	}
	recipients, err := queryMaps(ctx, a.pool, `
		SELECT r.id::text AS id, r.lead_id::text AS lead_id, l.lead_number, c.name AS company_name,
		       l.contact_name, l.email::text AS email, l.status_code, l.current_lead_score,
		       r.status, r.current_step, r.next_send_at, r.stop_reason, r.enrolled_at
		FROM crm_campaign_recipients r
		JOIN crm_leads l ON l.id=r.lead_id
		JOIN crm_companies c ON c.id=l.company_id
		WHERE r.campaign_id=$1 ORDER BY r.enrolled_at DESC LIMIT 1000`, id)
	if err != nil {
		return nil, err
	}
	logs, err := queryMaps(ctx, a.pool, `
		SELECT e.id::text AS id, e.lead_id::text AS lead_id, e.to_email::text AS to_email, e.template_key,
		       e.subject, e.status, e.delivery_status, e.provider, e.provider_message_id, e.attempt_count, e.last_error,
		       e.bounce_type, e.bounce_reason, e.first_opened_at, e.last_opened_at,
		       e.scheduled_for, e.sent_at, e.delivered_at, e.bounced_at, e.created_at
		FROM crm_email_logs e WHERE e.campaign_id=$1 ORDER BY e.created_at DESC LIMIT 200`, id)
	if err != nil {
		return nil, err
	}
	campaign["recipients"] = recipients
	campaign["email_logs"] = logs
	return campaign, nil
}

func (a *API) handleCRMGetCampaign(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	data, err := a.loadCRMCampaign(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, data, nil)
}

func (a *API) handleCRMUpdateCampaign(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var in struct {
		Name                 *string            `json:"name"`
		Description          *string            `json:"description"`
		Timezone             *string            `json:"timezone"`
		DailyLimit           *int               `json:"daily_limit"`
		QuietHoursStart      *int               `json:"quiet_hours_start"`
		QuietHoursEnd        *int               `json:"quiet_hours_end"`
		Steps                []crm.SequenceStep `json:"steps"`
		LeadIDs              []string           `json:"lead_ids"`
		CouponCampaignID     *string            `json:"coupon_campaign_id"`
		OpenTrackingEnabled  *bool              `json:"open_tracking_enabled"`
		ClickTrackingEnabled *bool              `json:"click_tracking_enabled"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if in.CouponCampaignID != nil && strings.TrimSpace(*in.CouponCampaignID) != "" && !validUUIDOrEmpty(*in.CouponCampaignID) {
		a.fail(w, r, invalid("coupon_campaign_id", "INVALID", "Coupon campaign id is invalid."))
		return
	}
	if in.Timezone != nil {
		if _, err := crm.ValidTimezone(*in.Timezone); err != nil {
			a.fail(w, r, invalid("timezone", "INVALID", "Use an IANA timezone."))
			return
		}
	}
	if in.DailyLimit != nil && (*in.DailyLimit < 1 || *in.DailyLimit > 100000) {
		a.fail(w, r, invalid("daily_limit", "INVALID", "Daily limit must be between 1 and 100000."))
		return
	}
	if in.QuietHoursStart != nil && (*in.QuietHoursStart < 0 || *in.QuietHoursStart > 23) {
		a.fail(w, r, invalid("quiet_hours_start", "INVALID", "Quiet hours must be between 0 and 23."))
		return
	}
	if in.QuietHoursEnd != nil && (*in.QuietHoursEnd < 0 || *in.QuietHoursEnd > 23) {
		a.fail(w, r, invalid("quiet_hours_end", "INVALID", "Quiet hours must be between 0 and 23."))
		return
	}
	var stepsJSON any
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(r.Context(), `SELECT status FROM crm_campaigns WHERE id=$1 FOR UPDATE`, id).Scan(&status); err != nil {
			if err == pgx.ErrNoRows {
				return errNotFound
			}
			return err
		}
		if status != "draft" && status != "paused" {
			return invalid("status", "CAMPAIGN_LOCKED", "Only draft or paused campaigns can be edited.")
		}
		if in.Steps != nil {
			if status != "draft" {
				return invalid("steps", "CAMPAIGN_LOCKED", "Steps can only be edited while the campaign is a draft.")
			}
			steps, err := validateStepsTx(r.Context(), tx, in.Steps, false)
			if err != nil {
				return err
			}
			raw, _ := json.Marshal(steps)
			stepsJSON = string(raw)
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_campaigns SET
				name=COALESCE(NULLIF($2,''), name), description=COALESCE($3, description),
				timezone=COALESCE($4, timezone), daily_limit=COALESCE($5, daily_limit),
				quiet_hours_start=COALESCE($6, quiet_hours_start), quiet_hours_end=COALESCE($7, quiet_hours_end),
				steps=COALESCE($8::jsonb, steps),
				coupon_campaign_id=CASE WHEN $9::boolean THEN NULLIF($10,'')::uuid ELSE coupon_campaign_id END,
				open_tracking_enabled=COALESCE($11, open_tracking_enabled),
				click_tracking_enabled=COALESCE($12, click_tracking_enabled),
				updated_at=now()
			WHERE id=$1`,
			id, strings.TrimSpace(valueOrEmpty(in.Name)), in.Description, in.Timezone, in.DailyLimit,
			in.QuietHoursStart, in.QuietHoursEnd, stepsJSON,
			in.CouponCampaignID != nil, strings.TrimSpace(valueOrEmpty(in.CouponCampaignID)),
			in.OpenTrackingEnabled, in.ClickTrackingEnabled); err != nil {
			return err
		}
		if len(in.LeadIDs) > 0 && status == "draft" {
			for _, leadID := range in.LeadIDs {
				if !validUUIDOrEmpty(leadID) || leadID == "" {
					return invalid("lead_ids", "INVALID", "Lead id is invalid.")
				}
				if _, err := tx.Exec(r.Context(), `
					INSERT INTO crm_campaign_recipients (campaign_id, lead_id, status)
					SELECT $1, l.id, 'pending' FROM crm_leads l
					WHERE l.id=$2 AND l.merged_into_id IS NULL
					ON CONFLICT (campaign_id, lead_id) DO NOTHING`, id, leadID); err != nil {
					return err
				}
			}
		}
		return crmAudit(r.Context(), tx, p, "crm.campaign_updated", "crm_campaign", id, nil, in, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	data, err := a.loadCRMCampaign(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, data, nil)
}

func (a *API) handleCRMCampaignAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	action := r.PathValue("action")
	var req struct {
		Reason string `json:"reason"`
	}
	// Allow empty body for convenience with explicit actions.
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &req); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status, timezone string
		var stepsRaw []byte
		var couponCampaignID *string
		if err := tx.QueryRow(r.Context(), `SELECT status, timezone, steps, coupon_campaign_id::text FROM crm_campaigns WHERE id=$1 FOR UPDATE`, id).
			Scan(&status, &timezone, &stepsRaw, &couponCampaignID); err != nil {
			if err == pgx.ErrNoRows {
				return errNotFound
			}
			return err
		}
		var steps []crm.SequenceStep
		_ = json.Unmarshal(stepsRaw, &steps)
		switch action {
		case "activate":
			if status != "draft" && status != "paused" {
				return invalid("status", "INVALID_STATE", "Only draft or paused campaigns can be activated.")
			}
			if _, err := validateStepsTx(r.Context(), tx, steps, true); err != nil {
				return err
			}
			// Coupon-linked or coupon-variable templates require an active coupon campaign.
			var couponCampaignStatus string
			if couponCampaignID != nil && *couponCampaignID != "" {
				if err := tx.QueryRow(r.Context(), `SELECT status FROM crm_coupon_campaigns WHERE id=$1`, *couponCampaignID).Scan(&couponCampaignStatus); err != nil {
					return invalid("coupon_campaign_id", "NOT_FOUND", "Coupon campaign no longer exists.")
				}
				if couponCampaignStatus != "active" {
					return invalid("coupon_campaign_id", "COUPON_CAMPAIGN_NOT_ACTIVE", "Activate the linked coupon campaign before activating this email campaign.")
				}
			}
			for _, step := range steps {
				var subject, body string
				if err := tx.QueryRow(r.Context(), `SELECT subject, body FROM crm_email_templates WHERE key=$1`, step.TemplateKey).Scan(&subject, &body); err == nil {
					if strings.Contains(subject+body, "{{coupon_") && (couponCampaignID == nil || *couponCampaignID == "") {
						return invalid("coupon_campaign_id", "COUPON_REQUIRED", "Template "+step.TemplateKey+" uses coupon variables; link a coupon campaign before activation.")
					}
				}
			}
			var recipientCount int
			if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM crm_campaign_recipients WHERE campaign_id=$1`, id).Scan(&recipientCount); err != nil {
				return err
			}
			if recipientCount == 0 {
				return invalid("audience", "EMPTY_AUDIENCE", "Add at least one recipient before activating the campaign.")
			}
			if status == "draft" {
				// Explicit Super Admin approval of audience, template and schedule.
				if _, err := tx.Exec(r.Context(), `
					UPDATE crm_campaigns SET status='active', approved_by=$2, approved_at=now(),
					       activated_by=$2, activated_at=now(), updated_at=now() WHERE id=$1`, id, p.User.ID); err != nil {
					return err
				}
				// Schedule first step relative to activation time.
				firstOffset := 0
				for _, s := range steps {
					if s.StepNo == 1 {
						firstOffset = s.DayOffset
						break
					}
				}
				loc, locErr := crm.ValidTimezone(timezone)
				if locErr != nil {
					loc, _ = crm.ValidTimezone(crm.DefaultTimezone)
				}
				nextAt := time.Now().Add(time.Duration(firstOffset) * 24 * time.Hour)
				nextAt = crm.NextAllowedSendTime(nextAt, loc, 0, 0)
				if _, err := tx.Exec(ctxWithTimeout(r), `
					UPDATE crm_campaign_recipients
					SET status='active', next_send_at=$2, stop_reason=NULL, enrolled_at=now(), updated_at=now()
					WHERE campaign_id=$1 AND status='pending'`, id, nextAt); err != nil {
					return err
				}
			} else {
				if _, err := tx.Exec(r.Context(), `
					UPDATE crm_campaigns SET status='active', updated_at=now() WHERE id=$1`, id); err != nil {
					return err
				}
				if _, err := tx.Exec(r.Context(), `
					UPDATE crm_campaign_recipients
					SET status='active', stop_reason=NULL, next_send_at=COALESCE(next_send_at, now()), updated_at=now()
					WHERE campaign_id=$1 AND status='paused' AND stop_reason='campaign_paused'`, id); err != nil {
					return err
				}
			}
		case "pause":
			if status != "active" {
				return invalid("status", "INVALID_STATE", "Only active campaigns can be paused.")
			}
			if _, err := tx.Exec(r.Context(), `UPDATE crm_campaigns SET status='paused', updated_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_campaign_recipients SET status='paused', stop_reason='campaign_paused', updated_at=now()
				WHERE campaign_id=$1 AND status='active'`, id); err != nil {
				return err
			}
		case "cancel":
			if status == "completed" || status == "cancelled" {
				return invalid("status", "INVALID_STATE", "Campaign is already closed.")
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_campaigns SET status='cancelled', cancelled_at=now(), updated_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_campaign_recipients SET status='cancelled', stop_reason='campaign_cancelled', updated_at=now()
				WHERE campaign_id=$1 AND status IN ('pending','active','paused')`, id); err != nil {
				return err
			}
		default:
			return invalid("action", "INVALID", "Action must be activate, pause or cancel.")
		}
		return crmAudit(r.Context(), tx, p, "crm.campaign_"+action, "crm_campaign", id,
			map[string]any{"status": status}, map[string]any{"status": action}, req.Reason)
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	data, err := a.loadCRMCampaign(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, data, nil)
}

func ctxWithTimeout(r *http.Request) context.Context {
	return r.Context()
}

func (a *API) handleCRMListEmailLogs(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	where := []string{"1=1"}
	args := []any{}
	add := func(column, value string) {
		if value == "" {
			return
		}
		args = append(args, value)
		where = append(where, column+" = $"+itoa(len(args)))
	}
	if v := strings.TrimSpace(r.URL.Query().Get("campaign_id")); v != "" {
		args = append(args, v)
		where = append(where, "e.campaign_id::text = $"+itoa(len(args)))
	}
	if v := strings.TrimSpace(r.URL.Query().Get("lead_id")); v != "" {
		args = append(args, v)
		where = append(where, "e.lead_id::text = $"+itoa(len(args)))
	}
	add("e.status", strings.TrimSpace(r.URL.Query().Get("status")))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 500 {
		limit = 100
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT e.id::text AS id, e.campaign_id::text AS campaign_id, cp.name AS campaign_name,
		       e.lead_id::text AS lead_id, l.lead_number, c.name AS company_name, e.to_email::text AS to_email,
		       e.template_key, e.subject, e.status, e.provider, e.provider_message_id, e.attempt_count,
		       e.last_error, e.scheduled_for, e.sent_at, e.delivered_at, e.bounced_at, e.created_at
		FROM crm_email_logs e
		LEFT JOIN crm_campaigns cp ON cp.id=e.campaign_id
		LEFT JOIN crm_leads l ON l.id=e.lead_id
		LEFT JOIN crm_companies c ON c.id=l.company_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY e.created_at DESC LIMIT $`+itoa(len(args)+1), append(args, limit)...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handleCRMBounceEmailLog(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &req); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var leadID *string
		var toEmail string
		if err := tx.QueryRow(r.Context(), `SELECT lead_id::text, to_email::text FROM crm_email_logs WHERE id=$1 FOR UPDATE`, id).
			Scan(&leadID, &toEmail); err != nil {
			if err == pgx.ErrNoRows {
				return errNotFound
			}
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_email_logs SET status='bounced', bounced_at=now(), last_error=COALESCE($2, last_error), updated_at=now()
			WHERE id=$1`, id, nullableString(req.Reason)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctxWithTimeout(r), `
			INSERT INTO crm_suppressions (email, reason, notes, lead_id, created_by)
			VALUES ($1::citext, 'bounce', $2, $3, $4)`, toEmail, nullableString(req.Reason), leadID, p.User.ID); err != nil {
			return err
		}
		if leadID != nil {
			if _, err := tx.Exec(r.Context(), `UPDATE crm_leads SET email_bounced=TRUE, updated_at=now() WHERE id=$1`, *leadID); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_campaign_recipients SET status='suppressed', stop_reason='bounced', updated_at=now()
				WHERE lead_id=$1 AND status IN ('active','pending','paused')`, *leadID); err != nil {
				return err
			}
		}
		return crmAudit(r.Context(), tx, p, "crm.email_bounced", "crm_email_log", id, nil,
			map[string]any{"to": toEmail, "lead_id": leadID, "reason": req.Reason}, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"id": id, "status": "bounced"}, nil)
}

func (a *API) handleCRMMarkEmailDelivered(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE crm_email_logs SET delivered_at=COALESCE(delivered_at, now()), updated_at=now()
		WHERE id=$1 AND status='sent'`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"id": id, "status": "delivered"}, nil)
}

// ---------------------------------------------------------------------------
// Suppression list and public unsubscribe
// ---------------------------------------------------------------------------

func (a *API) handleCRMListSuppressions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT s.id::text AS id, s.email::text AS email, s.phone, s.reason, s.notes,
		       s.lead_id::text AS lead_id, s.created_by::text AS created_by, s.created_at
		FROM crm_suppressions s ORDER BY s.created_at DESC LIMIT 300`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	// Include unsubscribe records not yet duplicated in suppressions.
	unsubs, err := queryMaps(r.Context(), a.pool, `
		SELECT u.id::text AS id, u.email::text AS email, u.lead_id::text AS lead_id, u.reason, u.source, u.created_at
		FROM crm_unsubscribes u ORDER BY u.created_at DESC LIMIT 300`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"suppressions": rows, "unsubscribes": unsubs}, nil)
}

func (a *API) handleCRMCreateSuppression(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		Email  string `json:"email"`
		Phone  string `json:"phone"`
		Reason string `json:"reason"`
		Notes  string `json:"notes"`
		LeadID string `json:"lead_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Email = crm.NormalizeEmail(req.Email)
	req.Phone = strings.TrimSpace(req.Phone)
	if req.Email == "" && req.Phone == "" {
		a.fail(w, r, invalid("email", "REQUIRED", "Provide an email address or phone number to suppress."))
		return
	}
	if req.Email != "" && !crm.ValidEmail(req.Email) {
		a.fail(w, r, invalid("email", "INVALID", "Email address is invalid."))
		return
	}
	if req.Reason == "" {
		req.Reason = "manual"
	}
	if req.Reason != "unsubscribe" && req.Reason != "bounce" && req.Reason != "complaint" && req.Reason != "manual" {
		a.fail(w, r, invalid("reason", "INVALID", "Suppression reason must be unsubscribe, bounce, complaint or manual."))
		return
	}
	if req.LeadID != "" && !validUUIDOrEmpty(req.LeadID) {
		a.fail(w, r, invalid("lead_id", "INVALID", "Lead is invalid."))
		return
	}
	var id string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO crm_suppressions (email, phone, reason, notes, lead_id, created_by)
			VALUES (NULLIF($1,'')::citext, NULLIF($2,''), $3, $4, NULLIF($5,'')::uuid, $6) RETURNING id::text`,
			req.Email, req.Phone, req.Reason, nullableString(req.Notes), req.LeadID, p.User.ID).Scan(&id); err != nil {
			return err
		}
		if req.Email != "" {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO crm_unsubscribes (email, lead_id, token, reason, source)
				VALUES ($1::citext, NULLIF($2,'')::uuid, $3, $4, 'admin_suppression')
				ON CONFLICT (email) DO NOTHING`, req.Email, req.LeadID, crm.RandomToken(24), nullableString(req.Notes)); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_leads SET email_opt_out=TRUE, updated_at=now()
				WHERE lower(email)=lower($1)`, req.Email); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_campaign_recipients SET status='suppressed', stop_reason='suppression_list', updated_at=now()
				WHERE lead_id IN (SELECT id FROM crm_leads WHERE lower(email)=lower($1))
				  AND status IN ('active','pending','paused')`, req.Email); err != nil {
				return err
			}
		}
		return crmAudit(r.Context(), tx, p, "crm.suppression_added", "crm_suppression", id, nil, req, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

func (a *API) handleCRMDeleteSuppression(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var email *string
	if err := a.pool.QueryRow(r.Context(), `DELETE FROM crm_suppressions WHERE id=$1 RETURNING email::text`, id).Scan(&email); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if email != nil {
		_, _ = a.pool.Exec(r.Context(), `DELETE FROM crm_unsubscribes WHERE lower(email)=lower($1)`, *email)
		_, _ = a.pool.Exec(r.Context(), `UPDATE crm_leads SET email_opt_out=FALSE, email_bounced=FALSE WHERE lower(email)=lower($1)`, *email)
	}
	_ = crmAudit(r.Context(), a.pool, p, "crm.suppression_removed", "crm_suppression", id, map[string]any{"email": email}, nil, "")
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) applyUnsubscribe(ctx context.Context, token string) (map[string]any, error) {
	var email string
	var leadID *string
	err := database.WithTx(ctx, a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			SELECT email::text, lead_id::text FROM crm_unsubscribes WHERE token=$1 FOR UPDATE`, token).Scan(&email, &leadID); err != nil {
			if err == pgx.ErrNoRows {
				return errNotFound
			}
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE crm_unsubscribes SET reason=COALESCE(reason, 'unsubscribed') WHERE token=$1`, token); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO crm_suppressions (email, reason, notes, lead_id)
			VALUES ($1::citext, 'unsubscribe', 'Unsubscribed via email link', $2)
			ON CONFLICT DO NOTHING`, email, leadID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE crm_leads SET email_opt_out=TRUE, updated_at=now() WHERE lower(email)=lower($1)`, email); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE crm_campaign_recipients SET status='suppressed', stop_reason='unsubscribed', updated_at=now()
			WHERE lead_id IN (SELECT id FROM crm_leads WHERE lower(email)=lower($1))
			  AND status IN ('active','pending','paused')`, email); err != nil {
			return err
		}
		var latestLogID, latestLeadID, latestCampaignID string
		if err := tx.QueryRow(ctx, `
			UPDATE crm_email_logs SET status='unsubscribed', updated_at=now()
			WHERE id = (
				SELECT id FROM crm_email_logs
				WHERE lower(to_email)=lower($1) AND status IN ('sent','delivered')
				ORDER BY created_at DESC LIMIT 1
			)
			RETURNING id::text, COALESCE(lead_id::text,''), COALESCE(campaign_id::text,'')`, email).
			Scan(&latestLogID, &latestLeadID, &latestCampaignID); err == nil {
			_, _ = tx.Exec(ctx, `
				INSERT INTO crm_email_events
					(email_log_id, lead_id, campaign_id, event_type, event_source, metadata)
				VALUES ($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,'unsubscribed','system',$4)`,
				latestLogID, latestLeadID, latestCampaignID, stringMustJSON(map[string]any{"email": email}))
		}
		if leadID != nil {
			if _, err := tx.Exec(ctx, `
				INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body)
				VALUES ($1,'system','Unsubscribed from marketing emails','Opted out via unsubscribe link')`, *leadID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"email": email, "unsubscribed": true}, nil
}

func (a *API) handlePublicCRMUnsubscribe(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	result, err := a.applyUnsubscribe(r.Context(), token)
	if err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `<!doctype html><html><head><title>Invalid unsubscribe link</title></head><body><h1>Invalid or expired unsubscribe link</h1><p>Please reply to the email you received and we will remove you from our list.</p></body></html>`)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `<!doctype html><html><head><title>Unsubscribed</title></head><body><h1>You have been unsubscribed</h1><p>%s will no longer receive marketing emails from Sewio.</p></body></html>`, result["email"])
}
