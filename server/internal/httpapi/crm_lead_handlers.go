package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

func asInt(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int16:
		return int(t)
	case int32:
		return int(t)
	case int64:
		return int(t)
	case float64:
		return int(t)
	case float32:
		return int(t)
	}
	return 0
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return crm.StringValue(v)
}

func validUUIDOrEmpty(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return true
	}
	_, err := uuid.Parse(value)
	return err == nil
}

type leadInput struct {
	CompanyName        string         `json:"company_name"`
	ContactName        string         `json:"contact_name"`
	Designation        string         `json:"designation"`
	Email              string         `json:"email"`
	Phone              string         `json:"phone"`
	WhatsApp           string         `json:"whatsapp"`
	Website            string         `json:"website"`
	City               string         `json:"city"`
	State              string         `json:"state"`
	Country            string         `json:"country"`
	BusinessCategory   string         `json:"business_category"`
	CompanySize        string         `json:"company_size"`
	EmployeeCount      *int           `json:"employee_count"`
	Source             string         `json:"source"`
	SourceURL          string         `json:"source_url"`
	OriginalLeadScore  *int           `json:"original_lead_score"`
	AssignedTo         *string        `json:"assigned_to"`
	Status             string         `json:"status_code"`
	Priority           string         `json:"priority"`
	QualificationLabel *string        `json:"qualification_label"`
	Notes              string         `json:"notes"`
	Discovery          map[string]any `json:"discovery"`
	DiscoveryVerified  map[string]any `json:"discovery_verified"`
}

func validateLeadInput(in *leadInput) error {
	in.CompanyName = strings.TrimSpace(in.CompanyName)
	in.Email = crm.NormalizeEmail(in.Email)
	in.Phone = strings.TrimSpace(in.Phone)
	if in.CompanyName == "" {
		return invalid("company_name", "REQUIRED", "Company name is required.")
	}
	if in.Email != "" && !crm.ValidEmail(in.Email) {
		return invalid("email", "INVALID", "Email address is invalid.")
	}
	if in.Phone != "" && !crm.ValidPhone(in.Phone) {
		return invalid("phone", "INVALID", "Phone number is invalid.")
	}
	if in.OriginalLeadScore != nil && (*in.OriginalLeadScore < 0 || *in.OriginalLeadScore > 100) {
		return invalid("original_lead_score", "INVALID", "Original lead score must be between 0 and 100.")
	}
	if in.EmployeeCount != nil && *in.EmployeeCount < 0 {
		return invalid("employee_count", "INVALID", "Employee count cannot be negative.")
	}
	if in.Status == "" {
		in.Status = "new"
	}
	if in.AssignedTo != nil && !validUUIDOrEmpty(*in.AssignedTo) {
		return invalid("assigned_to", "INVALID", "Assigned user is invalid.")
	}
	if in.QualificationLabel != nil && *in.QualificationLabel != "" {
		switch *in.QualificationLabel {
		case "excellent_fit", "good_fit", "possible_fit", "poor_fit", "not_qualified":
		default:
			return invalid("qualification_label", "INVALID", "Qualification label is not supported.")
		}
	}
	return nil
}

func (a *API) handleCRMCreateLead(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var in leadInput
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := validateLeadInput(&in); err != nil {
		a.fail(w, r, err)
		return
	}
	ok, err := stageExists(r.Context(), a.pool, in.Status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !ok {
		a.fail(w, r, invalid("status_code", "UNKNOWN_STAGE", "Lead status is not a configured pipeline stage."))
		return
	}
	phoneNorm := crm.NormalizePhone(in.Phone)
	companyKey := crm.NormalizeCompanyKey(in.CompanyName, in.City)
	if dup, err := findDuplicateLeadTx(r.Context(), a.pool, in.Email, phoneNorm, companyKey); err != nil {
		a.fail(w, r, err)
		return
	} else if dup != nil {
		details := []fieldError{{Field: "lead", Code: "DUPLICATE_LEAD", Message: "A lead with the same " + dup.reason + " already exists."}}
		if dup.leadID != nil {
			details[0].Message += " Existing lead: " + *dup.leadID
		}
		writeError(w, r, http.StatusConflict, "DUPLICATE_LEAD", details[0].Message, details...)
		return
	}
	if in.Discovery == nil {
		in.Discovery = map[string]any{}
	}
	if in.DiscoveryVerified == nil {
		in.DiscoveryVerified = map[string]any{}
	}
	discJSON, _ := json.Marshal(in.Discovery)
	verJSON, _ := json.Marshal(in.DiscoveryVerified)
	norm := map[string]any{
		"company_name": in.CompanyName, "city": in.City, "state": in.State, "country": in.Country,
		"website": in.Website, "business_category": in.BusinessCategory, "company_size": in.CompanySize,
		"employee_count": in.EmployeeCount, "contact_name": in.ContactName, "designation": in.Designation,
		"email": in.Email, "phone": in.Phone, "phone_normalized": phoneNorm, "whatsapp": in.WhatsApp,
		"source": in.Source, "source_url": in.SourceURL, "original_lead_score": in.OriginalLeadScore,
		"notes": in.Notes,
	}
	var leadID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		companyID, err := upsertCompanyTx(r.Context(), tx, norm, true)
		if err != nil {
			return err
		}
		leadNumber, err := nextLeadNumber(r.Context(), tx)
		if err != nil {
			return err
		}
		var emailPtr, phonePtr, phoneNormPtr *string
		if in.Email != "" {
			emailPtr = &in.Email
		}
		if in.Phone != "" {
			phonePtr = &in.Phone
		}
		if phoneNorm != "" {
			phoneNormPtr = &phoneNorm
		}
		var assigned *string
		if in.AssignedTo != nil && strings.TrimSpace(*in.AssignedTo) != "" {
			v := strings.TrimSpace(*in.AssignedTo)
			assigned = &v
		}
		var qual *string
		if in.QualificationLabel != nil && strings.TrimSpace(*in.QualificationLabel) != "" {
			v := strings.TrimSpace(*in.QualificationLabel)
			qual = &v
		}
		err = tx.QueryRow(r.Context(), `
			INSERT INTO crm_leads
				(lead_number, company_id, contact_name, designation, email, phone, phone_normalized,
				 whatsapp, website, source, source_url, original_lead_score, assigned_to, status_code,
				 priority, qualification_label, discovery, discovery_verified, notes, created_by)
			VALUES ($1,$2,$3,$4,$5::citext,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
			RETURNING id::text`,
			leadNumber, companyID, nullableString(in.ContactName), nullableString(in.Designation),
			emailPtr, phonePtr, phoneNormPtr, nullableString(in.WhatsApp), nullableString(in.Website),
			nullableString(in.Source), nullableString(in.SourceURL), in.OriginalLeadScore,
			assigned, in.Status, crm.NormalizePriority(in.Priority), qual,
			string(discJSON), string(verJSON), nullableString(in.Notes), p.User.ID).Scan(&leadID)
		if err != nil {
			return err
		}
		if err := insertPrimaryContactTx(r.Context(), tx, companyID, leadID, norm); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_status_history (lead_id, from_status_code, to_status_code, changed_by, reason)
			VALUES ($1,NULL,$2,$3,'Lead created')`, leadID, in.Status, p.User.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, created_by)
			VALUES ($1,'system','Lead created',$2)`, leadID, p.User.ID); err != nil {
			return err
		}
		if _, err := recalculateLeadScore(r.Context(), tx, leadID); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.lead_created", "crm_lead", leadID, nil, in, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	detail, err := a.loadCRMLead(r.Context(), leadID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, detail, nil)
}

type leadFilter struct {
	Search        string
	City          string
	State         string
	Category      string
	Status        string
	Qualification string
	Priority      string
	AssignedTo    string
	Source        string
	MinScore      *int
	MaxScore      *int
	From          *time.Time
	To            *time.Time
	NoNextAction  bool
}

func parseLeadFilter(r *http.Request) leadFilter {
	q := r.URL.Query()
	f := leadFilter{
		Search: strings.TrimSpace(q.Get("q")), City: strings.TrimSpace(q.Get("city")),
		State: strings.TrimSpace(q.Get("state")), Category: strings.TrimSpace(q.Get("business_category")),
		Status: strings.TrimSpace(q.Get("status")), Qualification: strings.TrimSpace(q.Get("qualification")),
		Priority: strings.TrimSpace(q.Get("priority")), AssignedTo: strings.TrimSpace(q.Get("assigned_to")),
		Source: strings.TrimSpace(q.Get("source")),
	}
	if raw := q.Get("min_score"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			f.MinScore = &n
		}
	}
	if raw := q.Get("max_score"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			f.MaxScore = &n
		}
	}
	if t, _ := parseDateParam(q.Get("from")); t != nil {
		f.From = t
	}
	if t, _ := parseDateParam(q.Get("to")); t != nil {
		end := t.Add(24 * time.Hour)
		if strings.Contains(q.Get("to"), "T") {
			end = t.Add(time.Second)
		}
		f.To = &end
	}
	return f
}

// leadWhere builds a parameterized WHERE clause for lead queries.
func leadWhere(f leadFilter, startIdx int) (string, []any) {
	clauses := []string{"l.merged_into_id IS NULL"}
	args := []any{}
	add := func(value any) string {
		args = append(args, value)
		return "$" + strconv.Itoa(startIdx+len(args)-1)
	}
	if f.Search != "" {
		p := add("%" + strings.ToLower(f.Search) + "%")
		clauses = append(clauses, "(lower(c.name) LIKE "+p+" OR lower(COALESCE(l.contact_name,'')) LIKE "+p+
			" OR lower(COALESCE(l.email::text,'')) LIKE "+p+" OR COALESCE(l.phone,'') LIKE "+p+
			" OR lower(COALESCE(c.city,'')) LIKE "+p+" OR lower(l.lead_number) LIKE "+p+")")
	}
	if f.City != "" {
		p := add(f.City)
		clauses = append(clauses, "lower(c.city) = lower("+p+")")
	}
	if f.State != "" {
		p := add(f.State)
		clauses = append(clauses, "lower(c.state) = lower("+p+")")
	}
	if f.Category != "" {
		p := add(f.Category)
		clauses = append(clauses, "lower(c.business_category) = lower("+p+")")
	}
	if f.Status != "" {
		p := add(f.Status)
		clauses = append(clauses, "l.status_code = "+p)
	}
	if f.Qualification != "" {
		p := add(f.Qualification)
		clauses = append(clauses, "l.qualification_label = "+p)
	}
	if f.Priority != "" {
		p := add(f.Priority)
		clauses = append(clauses, "l.priority = "+p)
	}
	if f.AssignedTo != "" {
		if f.AssignedTo == "unassigned" {
			clauses = append(clauses, "l.assigned_to IS NULL")
		} else {
			p := add(f.AssignedTo)
			clauses = append(clauses, "l.assigned_to::text = "+p)
		}
	}
	if f.Source != "" {
		p := add(f.Source)
		clauses = append(clauses, "lower(COALESCE(l.source,'')) = lower("+p+")")
	}
	if f.MinScore != nil {
		p := add(*f.MinScore)
		clauses = append(clauses, "l.current_lead_score >= "+p)
	}
	if f.MaxScore != nil {
		p := add(*f.MaxScore)
		clauses = append(clauses, "l.current_lead_score <= "+p)
	}
	if f.From != nil {
		p := add(*f.From)
		clauses = append(clauses, "l.created_at >= "+p)
	}
	if f.To != nil {
		p := add(*f.To)
		clauses = append(clauses, "l.created_at < "+p)
	}
	return strings.Join(clauses, " AND "), args
}

const leadSelectColumns = `
	l.id::text AS id, l.lead_number, l.company_id::text AS company_id,
	c.name AS company_name, c.website AS company_website, c.city, c.state, c.country,
	c.business_category, c.company_size, c.employee_count,
	l.contact_name, l.designation, l.email::text AS email, l.phone, l.whatsapp,
	l.source, l.source_url, l.original_lead_score, l.current_lead_score, l.engagement_score, l.manual_score, l.score_source,
	l.assigned_to::text AS assigned_to, u.display_name AS assigned_to_name,
	l.status_code, s.name AS status_name, l.priority, l.qualification_label,
	l.discovery, l.discovery_verified,
	l.sequence_paused, l.sequence_paused_reason, l.email_opt_out, l.email_bounced, l.replied_at,
	l.last_contacted_at, l.next_follow_up_at, l.converted_at, l.conversion_tenant_id::text AS conversion_tenant_id,
	l.conversion_plan_code, l.conversion_plan_name, l.subscription_value::float8 AS subscription_value,
	l.payment_status, l.acquisition_source, l.milestones, l.notes, l.created_at, l.updated_at`

const leadFromJoin = `
	FROM crm_leads l
	JOIN crm_companies c ON c.id=l.company_id
	JOIN crm_pipeline_stages s ON s.code=l.status_code
	LEFT JOIN users u ON u.id=l.assigned_to`

func (a *API) handleCRMListLeads(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	f := parseLeadFilter(r)
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 200 {
		limit = 50
	}
	where, args := leadWhere(f, 1)
	if r.URL.Query().Get("view") == "no_next_action" {
		where += ` AND l.next_follow_up_at IS NULL AND NOT (l.status_code IN ('converted','not_interested','lost'))`
	}
	var total int
	if err := a.pool.QueryRow(r.Context(), `SELECT count(*) `+leadFromJoin+` WHERE `+where, args...).Scan(&total); err != nil {
		a.fail(w, r, err)
		return
	}
	queryArgs := append(append([]any{}, args...), limit, (page-1)*limit)
	sql := `SELECT ` + leadSelectColumns + ` ` + leadFromJoin +
		` WHERE ` + where + ` ORDER BY l.updated_at DESC, l.id LIMIT $` + strconv.Itoa(len(args)+1) +
		` OFFSET $` + strconv.Itoa(len(args)+2)
	rows, err := queryMaps(r.Context(), a.pool, sql, queryArgs...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, map[string]any{"total": total, "page": page, "limit": limit})
}

func (a *API) loadCRMLead(ctx context.Context, id string) (map[string]any, error) {
	lead, err := queryOneMap(ctx, a.pool, `SELECT `+leadSelectColumns+` `+leadFromJoin+` WHERE l.id=$1 AND l.merged_into_id IS NULL`, id)
	if err != nil {
		return nil, err
	}
	children := map[string]string{
		"contacts": `SELECT ct.id::text AS id, ct.name, ct.designation, ct.email::text AS email, ct.phone, ct.whatsapp, ct.is_primary, ct.notes, ct.created_at
			FROM crm_contacts ct WHERE ct.company_id=$1 ORDER BY ct.is_primary DESC, ct.created_at`,
		"activities": `SELECT a.id::text AS id, a.activity_type, a.subject, a.body, a.metadata, a.occurred_at, a.created_by::text AS created_by, u.display_name AS created_by_name
			FROM crm_lead_activities a LEFT JOIN users u ON u.id=a.created_by WHERE a.lead_id=$1 ORDER BY a.occurred_at DESC, a.created_at DESC LIMIT 200`,
		"status_history": `SELECT h.id::text AS id, h.from_status_code, h.to_status_code, h.changed_by::text AS changed_by, u.display_name AS changed_by_name, h.reason, h.changed_at
			FROM crm_lead_status_history h LEFT JOIN users u ON u.id=h.changed_by WHERE h.lead_id=$1 ORDER BY h.changed_at DESC`,
		"follow_ups": `SELECT f.id::text AS id, f.lead_id::text AS lead_id, f.type, f.title, f.notes, f.assigned_to::text AS assigned_to, u.display_name AS assigned_to_name,
			f.due_at, f.reminder_at, f.reminder_schedule, f.status, f.outcome, f.completed_at, f.created_at
			FROM crm_follow_up_tasks f LEFT JOIN users u ON u.id=f.assigned_to WHERE f.lead_id=$1 ORDER BY f.due_at DESC`,
		"meetings": `SELECT m.id::text AS id, m.lead_id::text AS lead_id, m.title, m.contact_name, m.contact_email::text AS contact_email,
			m.meeting_date::text AS meeting_date, m.start_time::text AS start_time, m.duration_minutes, m.platform, m.meeting_url,
			m.assigned_to::text AS assigned_to, u.display_name AS assigned_to_name, m.notes, m.outcome, m.next_action, m.status,
			m.followup_task_id::text AS followup_task_id, m.created_at
			FROM crm_meetings m LEFT JOIN users u ON u.id=m.assigned_to WHERE m.lead_id=$1 ORDER BY m.meeting_date DESC, m.start_time DESC`,
		"offers": `SELECT o.id::text AS id, o.lead_id::text AS lead_id, o.offer_name, o.plan_code, o.plan_name,
			o.original_price::float8 AS original_price, o.offered_price::float8 AS offered_price,
			o.discount_percentage::float8 AS discount_percentage, o.discount_amount::float8 AS discount_amount,
			o.billing_frequency, o.trial_duration_days, o.user_count, o.branch_count, o.additional_modules,
			o.custom_development, o.valid_until::text AS valid_until, o.commercial_notes, o.status,
			o.created_at, o.sent_at, o.accepted_at
			FROM crm_offers o WHERE o.lead_id=$1 ORDER BY o.created_at DESC`,
		"feature_requests": `SELECT lf.id::text AS id, lf.feature_request_id::text AS feature_request_id, f.name, f.current_status,
			f.available_in_sewio, f.included_in_standard, f.requires_paid_customization,
			COALESCE(lf.description, f.description) AS description,
			COALESCE(lf.business_justification, f.business_justification) AS business_justification,
			lf.priority, lf.requested_at
			FROM crm_lead_feature_requests lf JOIN crm_feature_requests f ON f.id=lf.feature_request_id
			WHERE lf.lead_id=$1 ORDER BY lf.requested_at DESC`,
		"campaign_recipients": `SELECT r.id::text AS id, r.campaign_id::text AS campaign_id, cp.name AS campaign_name, cp.status AS campaign_status,
			r.status, r.current_step, r.next_send_at, r.stop_reason, r.enrolled_at
			FROM crm_campaign_recipients r JOIN crm_campaigns cp ON cp.id=r.campaign_id
			WHERE r.lead_id=$1 ORDER BY r.enrolled_at DESC`,
		"email_logs": `SELECT e.id::text AS id, e.campaign_id::text AS campaign_id, e.template_key, e.to_email::text AS to_email,
			e.subject, e.status, e.provider, e.provider_message_id, e.attempt_count, e.last_error,
			e.scheduled_for, e.sent_at, e.bounced_at, e.created_at
			FROM crm_email_logs e WHERE e.lead_id=$1 ORDER BY e.created_at DESC LIMIT 100`,
		"attributions": `SELECT sa.id::text AS id, sa.registered_email::text AS registered_email, sa.tenant_id::text AS tenant_id,
			sa.status, sa.match_method, sa.registration_source, sa.attribution_model, sa.attribution_window_days,
			sa.attributed_campaign_id::text AS attributed_campaign_id, cp.name AS attributed_campaign_name,
			sa.coupon_code, sa.first_touch_clicked_at, sa.last_touch_clicked_at, sa.signup_at
			FROM crm_signup_attributions sa LEFT JOIN crm_campaigns cp ON cp.id=sa.attributed_campaign_id
			WHERE sa.lead_id=$1 OR sa.token_lead_id=$1 ORDER BY sa.created_at DESC`,
		"coupon_assignments": `SELECT a.id::text AS id, a.coupon_id::text AS coupon_id, c.code, a.coupon_campaign_id::text AS coupon_campaign_id,
			cc.name AS coupon_campaign_name, a.status, a.assigned_at, a.emailed_at, a.clicked_at, a.applied_at, a.redeemed_at
			FROM crm_coupon_assignments a JOIN crm_coupons c ON c.id=a.coupon_id
			JOIN crm_coupon_campaigns cc ON cc.id=a.coupon_campaign_id
			WHERE a.lead_id=$1 ORDER BY a.assigned_at DESC`,
		"coupon_redemptions": `SELECT r.id::text AS id, r.coupon_code, r.coupon_campaign_id::text AS coupon_campaign_id,
			cc.name AS coupon_campaign_name, r.tenant_id::text AS tenant_id, r.plan_code, r.billing_frequency,
			r.original_price::float8 AS original_price, r.discount_applied::float8 AS discount_applied,
			r.final_price::float8 AS final_price, r.payment_status, r.redemption_status,
			r.applied_at, r.redeemed_at, r.payment_completed_at
			FROM crm_coupon_redemptions r JOIN crm_coupon_campaigns cc ON cc.id=r.coupon_campaign_id
			WHERE r.lead_id=$1 OR (r.tenant_id IS NOT NULL AND r.tenant_id=(SELECT conversion_tenant_id FROM crm_leads WHERE id=$1))
			ORDER BY r.created_at DESC`,
		"conversion": `SELECT cv.id::text AS id, cv.tenant_id::text AS tenant_id, t.display_name AS tenant_name, t.slug AS tenant_slug,
			cv.plan_code, cv.plan_name, cv.subscription_value::float8 AS subscription_value, cv.payment_status,
			cv.acquisition_source, cv.converted_at, cv.notes
			FROM crm_conversions cv JOIN tenants t ON t.id=cv.tenant_id WHERE cv.lead_id=$1`,
	}
	companyID := asString(lead["company_id"])
	for key, query := range children {
		arg := id
		if key == "contacts" {
			arg = companyID
		}
		rows, err := queryMaps(ctx, a.pool, query, arg)
		if err != nil {
			return nil, err
		}
		if key == "conversion" {
			if len(rows) > 0 {
				lead["conversion"] = rows[0]
			} else {
				lead["conversion"] = nil
			}
			continue
		}
		lead[key] = rows
	}
	return lead, nil
}

func (a *API) handleCRMGetLead(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	detail, err := a.loadCRMLead(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, detail, nil)
}

type leadUpdateInput struct {
	CompanyName        *string        `json:"company_name"`
	ContactName        *string        `json:"contact_name"`
	Designation        *string        `json:"designation"`
	Email              *string        `json:"email"`
	Phone              *string        `json:"phone"`
	WhatsApp           *string        `json:"whatsapp"`
	Website            *string        `json:"website"`
	City               *string        `json:"city"`
	State              *string        `json:"state"`
	Country            *string        `json:"country"`
	BusinessCategory   *string        `json:"business_category"`
	CompanySize        *string        `json:"company_size"`
	EmployeeCount      *int           `json:"employee_count"`
	Source             *string        `json:"source"`
	SourceURL          *string        `json:"source_url"`
	OriginalLeadScore  *int           `json:"original_lead_score"`
	AssignedTo         *string        `json:"assigned_to"`
	Priority           *string        `json:"priority"`
	QualificationLabel *string        `json:"qualification_label"`
	Notes              *string        `json:"notes"`
	Discovery          map[string]any `json:"discovery"`
	DiscoveryVerified  map[string]any `json:"discovery_verified"`
}

func (a *API) handleCRMUpdateLead(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var in leadUpdateInput
	if err := decodeJSON(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if in.Email != nil {
		v := crm.NormalizeEmail(*in.Email)
		in.Email = &v
		if v != "" && !crm.ValidEmail(v) {
			a.fail(w, r, invalid("email", "INVALID", "Email address is invalid."))
			return
		}
	}
	if in.Phone != nil {
		v := strings.TrimSpace(*in.Phone)
		in.Phone = &v
		if v != "" && !crm.ValidPhone(v) {
			a.fail(w, r, invalid("phone", "INVALID", "Phone number is invalid."))
			return
		}
	}
	if in.AssignedTo != nil && !validUUIDOrEmpty(*in.AssignedTo) {
		a.fail(w, r, invalid("assigned_to", "INVALID", "Assigned user is invalid."))
		return
	}
	if in.QualificationLabel != nil && *in.QualificationLabel != "" {
		switch *in.QualificationLabel {
		case "excellent_fit", "good_fit", "possible_fit", "poor_fit", "not_qualified":
		default:
			a.fail(w, r, invalid("qualification_label", "INVALID", "Qualification label is not supported."))
			return
		}
	}
	if in.OriginalLeadScore != nil && (*in.OriginalLeadScore < 0 || *in.OriginalLeadScore > 100) {
		a.fail(w, r, invalid("original_lead_score", "INVALID", "Original lead score must be between 0 and 100."))
		return
	}
	if in.EmployeeCount != nil && *in.EmployeeCount < 0 {
		a.fail(w, r, invalid("employee_count", "INVALID", "Employee count cannot be negative."))
		return
	}
	var before map[string]any
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		before, err = queryOneMap(r.Context(), tx, `
			SELECT l.id::text AS id, l.company_id::text AS company_id, l.contact_name, l.designation,
			       l.email::text AS email, l.phone, l.whatsapp, l.website, l.source, l.source_url,
			       l.original_lead_score, l.assigned_to::text AS assigned_to, l.priority, l.qualification_label,
			       l.notes, l.discovery, l.discovery_verified, c.name AS company_name, c.city, c.state, c.country,
			       c.business_category, c.company_size, c.employee_count, c.website AS company_website
			FROM crm_leads l JOIN crm_companies c ON c.id=l.company_id WHERE l.id=$1 AND l.merged_into_id IS NULL FOR UPDATE OF l`, id)
		if err != nil {
			return err
		}
		companyID := asString(before["company_id"])
		if in.Email != nil && *in.Email != "" {
			var conflict bool
			_ = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM crm_leads WHERE lower(email)=lower($1) AND id<>$2 AND merged_into_id IS NULL)`, *in.Email, id).Scan(&conflict)
			if conflict {
				return invalid("email", "DUPLICATE_EMAIL", "Another lead already uses this email address.")
			}
		}
		phoneNorm := ""
		if in.Phone != nil && *in.Phone != "" {
			phoneNorm = crm.NormalizePhone(*in.Phone)
			var conflict bool
			_ = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM crm_leads WHERE phone_normalized=$1 AND id<>$2 AND merged_into_id IS NULL)`, phoneNorm, id).Scan(&conflict)
			if conflict {
				return invalid("phone", "DUPLICATE_PHONE", "Another lead already uses this phone number.")
			}
		}
		var emailParam, phoneParam, phoneNormParam *string
		if in.Email != nil {
			if *in.Email == "" {
				emailParam = nil
			} else {
				emailParam = in.Email
			}
		}
		if in.Phone != nil {
			if *in.Phone == "" {
				phoneParam = nil
			} else {
				phoneParam = in.Phone
			}
		}
		if phoneNorm != "" {
			phoneNormParam = &phoneNorm
		}
		var assignedParam *string
		if in.AssignedTo != nil {
			if strings.TrimSpace(*in.AssignedTo) == "" {
				assignedParam = nil
			} else {
				v := strings.TrimSpace(*in.AssignedTo)
				assignedParam = &v
			}
		}
		// Company updates.
		companyName := asString(before["company_name"])
		city := asString(before["city"])
		if in.CompanyName != nil && strings.TrimSpace(*in.CompanyName) != "" {
			companyName = strings.TrimSpace(*in.CompanyName)
		}
		if in.City != nil && strings.TrimSpace(*in.City) != "" {
			city = strings.TrimSpace(*in.City)
		}
		newKey := crm.NormalizeCompanyKey(companyName, city)
		var keyConflict bool
		_ = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM crm_companies WHERE dedupe_key=$1 AND id<>$2)`, newKey, companyID).Scan(&keyConflict)
		if keyConflict {
			return invalid("company_name", "DUPLICATE_COMPANY", "Another company with this name and city already exists.")
		}
		discoveryParam, verifiedParam := any(nil), any(nil)
		if in.Discovery != nil {
			raw, _ := json.Marshal(in.Discovery)
			discoveryParam = string(raw)
		}
		if in.DiscoveryVerified != nil {
			raw, _ := json.Marshal(in.DiscoveryVerified)
			verifiedParam = string(raw)
		}
		var priority *string
		if in.Priority != nil {
			v := crm.NormalizePriority(*in.Priority)
			priority = &v
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_companies SET
				name = COALESCE(NULLIF($2,''), name),
				dedupe_key = $3,
				website = COALESCE($4, website),
				city = COALESCE($5, city),
				state = COALESCE($6, state),
				country = COALESCE($7, country),
				business_category = COALESCE($8, business_category),
				company_size = COALESCE($9, company_size),
				employee_count = COALESCE($10, employee_count),
				updated_at = now()
			WHERE id=$1`,
			companyID, strings.TrimSpace(valueOrEmpty(in.CompanyName)), newKey, in.Website,
			nullableStringPtr(in.City), in.State, in.Country, in.BusinessCategory, in.CompanySize, in.EmployeeCount); err != nil {
			return err
		}
		if in.Website != nil && strings.TrimSpace(*in.Website) != "" {
			if _, err := tx.Exec(r.Context(), `UPDATE crm_leads SET website=$2 WHERE id=$1`, id, strings.TrimSpace(*in.Website)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_leads SET
				contact_name = COALESCE($2, contact_name),
				designation = COALESCE($3, designation),
				email = CASE WHEN $4::boolean THEN $5::citext ELSE email END,
				phone = CASE WHEN $6::boolean THEN $7 ELSE phone END,
				phone_normalized = CASE WHEN $6::boolean THEN $8 ELSE phone_normalized END,
				whatsapp = COALESCE($9, whatsapp),
				source = COALESCE($10, source),
				source_url = COALESCE($11, source_url),
				original_lead_score = COALESCE($12, original_lead_score),
				assigned_to = CASE WHEN $13::boolean THEN $14::uuid ELSE assigned_to END,
				priority = COALESCE($15, priority),
				qualification_label = CASE WHEN $16::boolean THEN $17 ELSE qualification_label END,
				notes = COALESCE($18, notes),
				discovery = COALESCE($19::jsonb, discovery),
				discovery_verified = COALESCE($20::jsonb, discovery_verified),
				updated_at = now()
			WHERE id=$1`,
			id, nullableStringPtr(in.ContactName), nullableStringPtr(in.Designation),
			in.Email != nil, emailParam, in.Phone != nil, phoneParam, phoneNormParam,
			nullableStringPtr(in.WhatsApp), nullableStringPtr(in.Source), nullableStringPtr(in.SourceURL),
			in.OriginalLeadScore, in.AssignedTo != nil, assignedParam, priority,
			in.QualificationLabel != nil, nullableStringPtr(in.QualificationLabel),
			nullableStringPtr(in.Notes), discoveryParam, verifiedParam); err != nil {
			return err
		}
		// Keep the primary contact row in sync when present.
		_, _ = tx.Exec(r.Context(), `
			UPDATE crm_contacts SET
				name = COALESCE($2, name), designation = COALESCE($3, designation),
				email = CASE WHEN $4::boolean THEN $5::citext ELSE email END,
				phone = CASE WHEN $6::boolean THEN $7 ELSE phone END,
				whatsapp = COALESCE($8, whatsapp), updated_at = now()
			WHERE lead_id=$1 AND is_primary`,
			id, nullableStringPtr(in.ContactName), nullableStringPtr(in.Designation),
			in.Email != nil, emailParam, in.Phone != nil, phoneParam, nullableStringPtr(in.WhatsApp))
		if in.AssignedTo != nil || in.Discovery != nil || in.DiscoveryVerified != nil {
			if _, err := recalculateLeadScore(r.Context(), tx, id); err != nil {
				return err
			}
		}
		// Qualification label change is an important activity.
		if in.QualificationLabel != nil {
			_, _ = tx.Exec(r.Context(), `
				INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, created_by)
				VALUES ($1,'note','Qualification updated',$2,$3)`, id, "Qualification: "+*in.QualificationLabel, p.User.ID)
		}
		return crmAudit(r.Context(), tx, p, "crm.lead_updated", "crm_lead", id, before, in, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	detail, err := a.loadCRMLead(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, detail, nil)
}

func valueOrEmpty(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func nullableStringPtr(v *string) *string {
	if v == nil {
		return nil
	}
	s := strings.TrimSpace(*v)
	if s == "" {
		return nil
	}
	return &s
}

func (a *API) handleCRMChangeLeadStatus(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		StatusCode string `json:"status_code"`
		Reason     string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.StatusCode = strings.ToLower(strings.TrimSpace(req.StatusCode))
	if req.StatusCode == "" {
		a.fail(w, r, invalid("status_code", "REQUIRED", "Status is required."))
		return
	}
	ok, err := stageExists(r.Context(), a.pool, req.StatusCode)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !ok {
		a.fail(w, r, invalid("status_code", "UNKNOWN_STAGE", "Lead status is not a configured pipeline stage."))
		return
	}
	var before, after map[string]any
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var current string
		if err := tx.QueryRow(r.Context(), `SELECT status_code FROM crm_leads WHERE id=$1 AND merged_into_id IS NULL FOR UPDATE`, id).Scan(&current); err != nil {
			return err
		}
		if current == req.StatusCode {
			return nil
		}
		before = map[string]any{"status_code": current}
		after = map[string]any{"status_code": req.StatusCode}
		if _, err := tx.Exec(r.Context(), `UPDATE crm_leads SET status_code=$2, updated_at=now() WHERE id=$1`, id, req.StatusCode); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_status_history (lead_id, from_status_code, to_status_code, changed_by, reason)
			VALUES ($1,$2,$3,$4,$5)`, id, current, req.StatusCode, p.User.ID, nullableString(req.Reason)); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
			VALUES ($1,'status_change',$2,$3,$4,$5)`,
			id, "Status changed to "+req.StatusCode, nullableString(req.Reason),
			map[string]any{"from": current, "to": req.StatusCode}, p.User.ID); err != nil {
			return err
		}
		if crm.StageStopStatuses(req.StatusCode) {
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_campaign_recipients SET status='stopped', stop_reason=$2, updated_at=now()
				WHERE lead_id=$1 AND status IN ('active','pending','paused')`, id, "lead_"+req.StatusCode); err != nil {
				return err
			}
		}
		if req.StatusCode == "trial_offered" {
			_, _ = tx.Exec(r.Context(), `
				UPDATE crm_leads SET milestones = milestones || jsonb_build_object('trial_started', COALESCE(milestones->>'trial_started', to_char(now() AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')))
				WHERE id=$1`, id)
		}
		return crmAudit(r.Context(), tx, p, "crm.lead_status_changed", "crm_lead", id, before, after, req.Reason)
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	detail, err := a.loadCRMLead(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, detail, nil)
}

func (a *API) handleCRMAddLeadActivity(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		ActivityType string `json:"activity_type"`
		Subject      string `json:"subject"`
		Body         string `json:"body"`
		OccurredAt   string `json:"occurred_at"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	allowed := map[string]bool{"note": true, "call": true, "email": true, "meeting": true, "whatsapp": true, "research": true, "task": true, "commercial_discussion": true}
	if !allowed[req.ActivityType] {
		a.fail(w, r, invalid("activity_type", "INVALID", "Activity type is not supported."))
		return
	}
	if strings.TrimSpace(req.Subject) == "" && strings.TrimSpace(req.Body) == "" {
		a.fail(w, r, invalid("body", "REQUIRED", "Add a subject or note body."))
		return
	}
	occurredAt := time.Now()
	if req.OccurredAt != "" {
		if t, err := time.Parse(time.RFC3339, req.OccurredAt); err == nil {
			occurredAt = t
		} else {
			a.fail(w, r, invalid("occurred_at", "INVALID", "Use an ISO-8601 timestamp."))
			return
		}
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM crm_leads WHERE id=$1 AND merged_into_id IS NULL)`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errNotFound
		}
		var activityID string
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, occurred_at, created_by)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id::text`,
			id, req.ActivityType, nullableString(req.Subject), nullableString(req.Body), occurredAt, p.User.ID).Scan(&activityID); err != nil {
			return err
		}
		if req.ActivityType == "call" || req.ActivityType == "email" || req.ActivityType == "whatsapp" || req.ActivityType == "meeting" {
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_leads SET
					last_contacted_at=GREATEST(COALESCE(last_contacted_at, $2), $2),
					milestones = milestones || jsonb_build_object('first_contacted',
						COALESCE(milestones->>'first_contacted', to_char($2 AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')))
				WHERE id=$1`, id, occurredAt); err != nil {
				return err
			}
		}
		return crmAudit(r.Context(), tx, p, "crm.lead_activity_added", "crm_lead", id, nil, map[string]any{"activity_id": activityID, "type": req.ActivityType}, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	detail, err := a.loadCRMLead(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, detail, nil)
}

func (a *API) handleCRMScoreLead(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Mode        string `json:"mode"`
		ManualScore *int   `json:"manual_score"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var score int
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var source string
		var beforeScore int
		if err := tx.QueryRow(r.Context(), `SELECT score_source, current_lead_score FROM crm_leads WHERE id=$1 AND merged_into_id IS NULL FOR UPDATE`, id).Scan(&source, &beforeScore); err != nil {
			return err
		}
		switch req.Mode {
		case "manual":
			if req.ManualScore == nil || *req.ManualScore < 0 || *req.ManualScore > 100 {
				return invalid("manual_score", "INVALID", "Manual score must be between 0 and 100.")
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_leads SET manual_score=$2, score_source='manual', current_lead_score=$2, updated_at=now() WHERE id=$1`,
				id, *req.ManualScore); err != nil {
				return err
			}
			score = *req.ManualScore
		case "auto", "":
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_leads SET manual_score=NULL, score_source='auto', updated_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
			var err error
			score, err = recalculateLeadScore(r.Context(), tx, id)
			if err != nil {
				return err
			}
		default:
			return invalid("mode", "INVALID", "Mode must be auto or manual.")
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
			VALUES ($1,'note',$2,$3,$4,$5)`,
			id, "Lead score updated", nil, map[string]any{"before": beforeScore, "after": score, "mode": req.Mode, "score_source": req.Mode}, p.User.ID); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.lead_score_updated", "crm_lead", id,
			map[string]any{"score": beforeScore, "source": source}, map[string]any{"score": score, "source": req.Mode}, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	detail, err := a.loadCRMLead(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, detail, nil)
}

func (a *API) handleCRMLeadReply(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Notes string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var current string
		if err := tx.QueryRow(r.Context(), `SELECT status_code FROM crm_leads WHERE id=$1 AND merged_into_id IS NULL FOR UPDATE`, id).Scan(&current); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_leads SET replied_at=now(),
				milestones = milestones || jsonb_build_object('first_response',
					COALESCE(milestones->>'first_response', to_char(now() AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')))
			WHERE id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_campaign_recipients SET status='stopped', stop_reason='replied', updated_at=now()
			WHERE lead_id=$1 AND status IN ('active','pending','paused')`, id); err != nil {
			return err
		}
		if current == "first_email_sent" || current == "follow_up_pending" || current == "new" {
			if _, err := tx.Exec(r.Context(), `UPDATE crm_leads SET status_code='contacted' WHERE id=$1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO crm_lead_status_history (lead_id, from_status_code, to_status_code, changed_by, reason)
				VALUES ($1,$2,'contacted',$3,'Lead replied')`, id, current, p.User.ID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, created_by)
			VALUES ($1,'reply','Lead replied',$2,$3)`, id, nullableString(req.Notes), p.User.ID); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.lead_replied", "crm_lead", id, nil, map[string]any{"notes": req.Notes}, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	detail, err := a.loadCRMLead(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, detail, nil)
}

func (a *API) handleCRMLeadSequence(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Action != "pause" && req.Action != "resume" {
		a.fail(w, r, invalid("action", "INVALID", "Action must be pause or resume."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM crm_leads WHERE id=$1 AND merged_into_id IS NULL)`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errNotFound
		}
		if req.Action == "pause" {
			if _, err := tx.Exec(r.Context(), `UPDATE crm_leads SET sequence_paused=TRUE, sequence_paused_reason=$2, updated_at=now() WHERE id=$1`, id, nullableString(req.Reason)); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_campaign_recipients SET status='paused', stop_reason='sequence_paused', updated_at=now()
				WHERE lead_id=$1 AND status='active'`, id); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(r.Context(), `UPDATE crm_leads SET sequence_paused=FALSE, sequence_paused_reason=NULL, updated_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE crm_campaign_recipients SET status='active', stop_reason=NULL, next_send_at=now(), updated_at=now()
				WHERE lead_id=$1 AND status='paused' AND stop_reason IN ('sequence_paused','meeting_scheduled')`, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, created_by)
			VALUES ($1,'sequence',$2,$3,$4)`, id, "Email sequence "+req.Action+"d", nullableString(req.Reason), p.User.ID); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.lead_sequence_"+req.Action, "crm_lead", id, nil, map[string]any{"reason": req.Reason}, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	detail, err := a.loadCRMLead(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, detail, nil)
}

func (a *API) handleCRMConvertLead(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		TenantID          string         `json:"tenant_id"`
		PlanCode          string         `json:"plan_code"`
		SubscriptionValue *float64       `json:"subscription_value"`
		PaymentStatus     string         `json:"payment_status"`
		AcquisitionSource string         `json:"acquisition_source"`
		Notes             string         `json:"notes"`
		Milestones        map[string]any `json:"milestones"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if !validUUIDOrEmpty(req.TenantID) || strings.TrimSpace(req.TenantID) == "" {
		a.fail(w, r, invalid("tenant_id", "REQUIRED", "Link the lead to an existing Sewio tenant. CRM never creates duplicate organizations."))
		return
	}
	if req.SubscriptionValue != nil && *req.SubscriptionValue < 0 {
		a.fail(w, r, invalid("subscription_value", "INVALID", "Subscription value cannot be negative."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var currentStatus string
		var companyID string
		if err := tx.QueryRow(r.Context(), `SELECT status_code, company_id::text FROM crm_leads WHERE id=$1 AND merged_into_id IS NULL FOR UPDATE`, id).
			Scan(&currentStatus, &companyID); err != nil {
			return err
		}
		var tenantExists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM tenants WHERE id=$1)`, req.TenantID).Scan(&tenantExists); err != nil {
			return err
		}
		if !tenantExists {
			return invalid("tenant_id", "NOT_FOUND", "Tenant does not exist.")
		}
		var existingConversionTenant *string
		var existingTenantLead *string
		_ = tx.QueryRow(r.Context(), `SELECT tenant_id::text FROM crm_conversions WHERE lead_id=$1`, id).Scan(&existingConversionTenant)
		if existingConversionTenant != nil && *existingConversionTenant != req.TenantID {
			return invalid("tenant_id", "ALREADY_CONVERTED", "Lead is already converted to a different tenant.")
		}
		_ = tx.QueryRow(r.Context(), `SELECT lead_id::text FROM crm_conversions WHERE tenant_id=$1 AND lead_id<>$2`, req.TenantID, id).Scan(&existingTenantLead)
		if existingTenantLead != nil {
			return invalid("tenant_id", "TENANT_ALREADY_LINKED", "This tenant is already linked to another converted lead.")
		}
		planCode := strings.TrimSpace(req.PlanCode)
		var planName *string
		if planCode != "" {
			var name string
			err := tx.QueryRow(r.Context(), `SELECT name FROM plans WHERE code=$1`, planCode).Scan(&name)
			if err == pgx.ErrNoRows {
				return invalid("plan_code", "UNKNOWN_PLAN", "Subscription plan does not exist.")
			}
			if err != nil {
				return err
			}
			planName = &name
		}
		paymentStatus := strings.TrimSpace(req.PaymentStatus)
		paid := paymentStatus == "paid" || paymentStatus == "received" || paymentStatus == "succeeded"
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_leads SET
				status_code='converted', converted_at=COALESCE(converted_at, now()), conversion_tenant_id=$2,
				conversion_plan_code=COALESCE(NULLIF($3,''), conversion_plan_code),
				conversion_plan_name=COALESCE($4, conversion_plan_name),
				subscription_value=COALESCE($5, subscription_value),
				payment_status=COALESCE(NULLIF($6,''), payment_status),
				acquisition_source=COALESCE(NULLIF($7,''), acquisition_source, source),
				converted_by=$8,
				milestones = milestones || $9::jsonb ||
					jsonb_build_object('account_created', COALESCE(milestones->>'account_created', to_char(now() AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'))) ||
					CASE WHEN $10::boolean THEN jsonb_build_object('first_payment_received', COALESCE(milestones->>'first_payment_received', to_char(now() AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'))) ELSE '{}'::jsonb END,
				updated_at=now()
			WHERE id=$1`,
			id, req.TenantID, planCode, planName, req.SubscriptionValue, paymentStatus,
			strings.TrimSpace(req.AcquisitionSource), p.User.ID, milestonesJSON(req.Milestones), paid); err != nil {
			return err
		}
		if currentStatus != "converted" {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO crm_lead_status_history (lead_id, from_status_code, to_status_code, changed_by, reason)
				VALUES ($1,$2,'converted',$3,'Converted and linked to Sewio tenant')`, id, currentStatus, p.User.ID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_conversions (lead_id, tenant_id, plan_code, plan_name, subscription_value, payment_status, acquisition_source, converted_by, notes)
			VALUES ($1,$2,NULLIF($3,''),$4,$5,NULLIF($6,''),NULLIF($7,''),$8,NULLIF($9,''))
			ON CONFLICT (lead_id) DO UPDATE SET
				tenant_id=EXCLUDED.tenant_id, plan_code=EXCLUDED.plan_code, plan_name=EXCLUDED.plan_name,
				subscription_value=EXCLUDED.subscription_value, payment_status=EXCLUDED.payment_status,
				acquisition_source=EXCLUDED.acquisition_source, notes=EXCLUDED.notes`,
			id, req.TenantID, planCode, planName, req.SubscriptionValue, paymentStatus,
			strings.TrimSpace(req.AcquisitionSource), p.User.ID, req.Notes); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_campaign_recipients SET status='stopped', stop_reason='converted', updated_at=now()
			WHERE lead_id=$1 AND status IN ('active','pending','paused')`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
			VALUES ($1,'conversion','Lead converted to customer',$2,$3,$4)`,
			id, nullableString(req.Notes), map[string]any{"tenant_id": req.TenantID, "plan_code": planCode, "payment_status": paymentStatus}, p.User.ID); err != nil {
			return err
		}
		if err := syncConversionAttributionTx(r.Context(), tx, id, req.TenantID, req.SubscriptionValue, paymentStatus, planCode, time.Now()); err != nil {
			return err
		}
		if _, err := recalculateEngagementScore(r.Context(), tx, id); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.lead_converted", "crm_lead", id,
			map[string]any{"status_code": currentStatus},
			map[string]any{"status_code": "converted", "tenant_id": req.TenantID, "plan_code": planCode,
				"subscription_value": req.SubscriptionValue, "payment_status": paymentStatus}, req.Notes)
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	detail, err := a.loadCRMLead(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, detail, nil)
}

func milestonesJSON(m map[string]any) string {
	if m == nil {
		m = map[string]any{}
	}
	raw, _ := json.Marshal(m)
	return string(raw)
}

func (a *API) handleCRMUpdateConversion(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		SubscriptionValue *float64 `json:"subscription_value"`
		PaymentStatus     *string  `json:"payment_status"`
		PlanCode          *string  `json:"plan_code"`
		Notes             *string  `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.SubscriptionValue != nil && *req.SubscriptionValue < 0 {
		a.fail(w, r, invalid("subscription_value", "INVALID", "Subscription value cannot be negative."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var tenantID string
		if err := tx.QueryRow(r.Context(), `SELECT COALESCE(conversion_tenant_id::text,'') FROM crm_leads WHERE id=$1 AND merged_into_id IS NULL FOR UPDATE`, id).Scan(&tenantID); err != nil {
			return err
		}
		if tenantID == "" {
			return invalid("conversion", "NOT_CONVERTED", "Convert the lead before updating conversion details.")
		}
		var planName *string
		if req.PlanCode != nil && strings.TrimSpace(*req.PlanCode) != "" {
			var name string
			if err := tx.QueryRow(r.Context(), `SELECT name FROM plans WHERE code=$1`, strings.TrimSpace(*req.PlanCode)).Scan(&name); err != nil {
				if err == pgx.ErrNoRows {
					return invalid("plan_code", "UNKNOWN_PLAN", "Subscription plan does not exist.")
				}
				return err
			}
			planName = &name
		}
		paid := req.PaymentStatus != nil && (*req.PaymentStatus == "paid" || *req.PaymentStatus == "received" || *req.PaymentStatus == "succeeded")
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_leads SET
				subscription_value=COALESCE($2, subscription_value),
				payment_status=COALESCE(NULLIF($3,''), payment_status),
				conversion_plan_code=COALESCE(NULLIF($4,''), conversion_plan_code),
				conversion_plan_name=COALESCE($5, conversion_plan_name),
				milestones = CASE WHEN $6::boolean THEN milestones || jsonb_build_object('first_payment_received',
					COALESCE(milestones->>'first_payment_received', to_char(now() AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'))) ELSE milestones END,
				updated_at=now()
			WHERE id=$1`,
			id, req.SubscriptionValue, nullableStringPtr(req.PaymentStatus), nullableStringPtr(req.PlanCode), planName, paid); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_conversions SET
				subscription_value=COALESCE($2, subscription_value),
				payment_status=COALESCE(NULLIF($3,''), payment_status),
				plan_code=COALESCE(NULLIF($4,''), plan_code), plan_name=COALESCE($5, plan_name),
				notes=COALESCE($6, notes)
			WHERE lead_id=$1`,
			id, req.SubscriptionValue, nullableStringPtr(req.PaymentStatus), nullableStringPtr(req.PlanCode), planName, nullableStringPtr(req.Notes)); err != nil {
			return err
		}
		effectivePayment := ""
		if req.PaymentStatus != nil {
			effectivePayment = *req.PaymentStatus
		}
		if err := syncConversionAttributionTx(r.Context(), tx, id, tenantID, req.SubscriptionValue, effectivePayment, valueOrEmpty(req.PlanCode), time.Now()); err != nil {
			return err
		}
		if _, err := recalculateEngagementScore(r.Context(), tx, id); err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.conversion_updated", "crm_lead", id, nil, req, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	detail, err := a.loadCRMLead(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, detail, nil)
}

func (a *API) handleCRMListCompanies(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT c.id::text AS id, c.name, c.website, c.city, c.state, c.country, c.business_category,
		       c.company_size, c.employee_count, c.notes, c.created_at,
		       (SELECT count(*) FROM crm_leads l WHERE l.company_id=c.id AND l.merged_into_id IS NULL) AS lead_count,
		       (SELECT count(*) FROM crm_leads l WHERE l.company_id=c.id AND l.converted_at IS NOT NULL) AS converted_count,
		       (SELECT max(l.current_lead_score) FROM crm_leads l WHERE l.company_id=c.id AND l.merged_into_id IS NULL) AS top_score
		FROM crm_companies c
		WHERE ($1 = '' OR lower(c.name) LIKE '%'||lower($1)||'%' OR lower(COALESCE(c.city,'')) LIKE '%'||lower($1)||'%'
		       OR lower(COALESCE(c.business_category,'')) LIKE '%'||lower($1)||'%')
		ORDER BY c.updated_at DESC LIMIT 200`, search)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handleCRMGetCompany(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	company, err := queryOneMap(r.Context(), a.pool, `
		SELECT id::text AS id, name, website, city, state, country, business_category, company_size,
		       employee_count, notes, created_at, updated_at FROM crm_companies WHERE id=$1`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	leads, err := queryMaps(r.Context(), a.pool, `
		SELECT l.id::text AS id, l.lead_number, l.contact_name, l.email::text AS email, l.phone,
		       l.status_code, s.name AS status_name, l.current_lead_score, l.converted_at, l.next_follow_up_at
		FROM crm_leads l JOIN crm_pipeline_stages s ON s.code=l.status_code
		WHERE l.company_id=$1 AND l.merged_into_id IS NULL ORDER BY l.created_at DESC`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	contacts, err := queryMaps(r.Context(), a.pool, `
		SELECT id::text AS id, lead_id::text AS lead_id, name, designation, email::text AS email, phone, whatsapp, is_primary, notes
		FROM crm_contacts WHERE company_id=$1 ORDER BY is_primary DESC, created_at`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	offers, err := queryMaps(r.Context(), a.pool, `
		SELECT id::text AS id, lead_id::text AS lead_id, offer_name, offered_price::float8 AS offered_price,
		       original_price::float8 AS original_price, status, valid_until::text AS valid_until, created_at
		FROM crm_offers WHERE company_id=$1 ORDER BY created_at DESC`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	meetings, err := queryMaps(r.Context(), a.pool, `
		SELECT id::text AS id, lead_id::text AS lead_id, title, meeting_date::text AS meeting_date,
		       start_time::text AS start_time, duration_minutes, outcome, status
		FROM crm_meetings WHERE company_id=$1 ORDER BY meeting_date DESC, start_time DESC`, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"company": company, "leads": leads, "contacts": contacts, "offers": offers, "meetings": meetings,
	}, nil)
}
