package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sewio/sewio/internal/identity"
)

type crmAnalyticsFilter struct {
	CampaignID       string
	From, To         *time.Time
	City, State      string
	Category         string
	LeadStatus       string
	AssignedTo       string
	CouponCampaignID string
	PlanCode         string
}

func parseCRMAnalyticsFilter(r *http.Request) (crmAnalyticsFilter, error) {
	q := r.URL.Query()
	f := crmAnalyticsFilter{
		CampaignID: strings.TrimSpace(q.Get("campaign_id")),
		City:       strings.TrimSpace(q.Get("city")), State: strings.TrimSpace(q.Get("state")),
		Category:         strings.TrimSpace(q.Get("business_category")),
		LeadStatus:       strings.TrimSpace(q.Get("lead_status")),
		AssignedTo:       strings.TrimSpace(q.Get("assigned_to")),
		CouponCampaignID: strings.TrimSpace(q.Get("coupon_campaign_id")),
		PlanCode:         strings.TrimSpace(q.Get("plan_code")),
	}
	if f.LeadStatus == "" {
		f.LeadStatus = strings.TrimSpace(q.Get("status"))
	}
	from, err := parseDateParam(q.Get("from"))
	if err != nil {
		return f, err
	}
	to, err := parseDateParam(q.Get("to"))
	if err != nil {
		return f, err
	}
	if to != nil {
		// Treat a date-only "to" as inclusive through end of day.
		if len(strings.TrimSpace(q.Get("to"))) == 10 {
			end := to.Add(24 * time.Hour)
			to = &end
		} else {
			end := to.Add(time.Second)
			to = &end
		}
	}
	f.From, f.To = from, to
	return f, nil
}

func crmRate(numerator, denominator float64) float64 {
	if denominator <= 0 {
		return 0
	}
	return round2(numerator / denominator * 100)
}

func finalizeCRMMetrics(row map[string]any) map[string]any {
	get := func(key string) float64 { return asFloat(row[key]) }
	attempted := get("attempted")
	delivered := get("delivered")
	bounced := get("bounced")
	failed := get("failed")
	uniqueOpens := get("unique_opens")
	uniqueClicks := get("unique_clicks")
	signups := get("signup_conversions")
	paying := get("paying_customers")
	revenue := get("revenue_attributed")
	row["delivery_rate"] = crmRate(delivered, attempted)
	row["delivery_failure_rate"] = crmRate(failed+bounced, attempted)
	row["bounce_rate"] = crmRate(bounced, attempted)
	row["unique_open_rate"] = crmRate(uniqueOpens, delivered)
	row["total_open_rate"] = crmRate(get("total_opens"), delivered)
	row["unique_click_rate"] = crmRate(uniqueClicks, delivered)
	row["click_through_rate"] = crmRate(uniqueClicks, delivered)
	row["click_to_open_rate"] = crmRate(uniqueClicks, uniqueOpens)
	row["unsubscribe_rate"] = crmRate(get("unsubscribed"), delivered)
	row["campaign_conversion_rate"] = crmRate(signups, delivered)
	row["paying_conversion_rate"] = crmRate(paying, signups)
	if paying > 0 {
		row["average_revenue_per_converted_lead"] = round2(revenue / paying)
	} else {
		row["average_revenue_per_converted_lead"] = 0.0
	}
	return row
}

// handleCRMCampaignAnalytics returns email performance, coupon and conversion
// metrics per campaign and in total for the selected filters. Open metrics are
// explicitly labelled as estimated and rates expose their denominators.
func (a *API) handleCRMCampaignAnalytics(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	f, err := parseCRMAnalyticsFilter(r)
	if err != nil {
		a.fail(w, r, invalid("date", "INVALID", "Date filters are invalid."))
		return
	}

	// Email log filters.
	logWhere := []string{"e.campaign_id IS NOT NULL"}
	logArgs := []any{}
	addLog := func(value any, clause string) {
		logArgs = append(logArgs, value)
		logWhere = append(logWhere, strings.ReplaceAll(clause, "?", "$"+strconv.Itoa(len(logArgs))))
	}
	if f.CampaignID != "" {
		addLog(f.CampaignID, "e.campaign_id::text = ?")
	}
	if f.From != nil {
		addLog(*f.From, "e.created_at >= ?")
	}
	if f.To != nil {
		addLog(*f.To, "e.created_at < ?")
	}
	if f.City != "" {
		addLog(f.City, "lower(c.city) = lower(?)")
	}
	if f.State != "" {
		addLog(f.State, "lower(c.state) = lower(?)")
	}
	if f.Category != "" {
		addLog(f.Category, "lower(c.business_category) = lower(?)")
	}
	if f.LeadStatus != "" {
		addLog(f.LeadStatus, "l.status_code = ?")
	}
	if f.AssignedTo != "" {
		if f.AssignedTo == "unassigned" {
			logWhere = append(logWhere, "l.assigned_to IS NULL")
		} else {
			addLog(f.AssignedTo, "l.assigned_to::text = ?")
		}
	}
	if f.CouponCampaignID != "" {
		addLog(f.CouponCampaignID, "EXISTS (SELECT 1 FROM crm_coupon_assignments ca WHERE ca.email_log_id=e.id AND ca.coupon_campaign_id::text = ?)")
	}
	if f.PlanCode != "" {
		addLog(f.PlanCode, "l.conversion_plan_code = ?")
	}
	emailRows, err := queryMaps(r.Context(), a.pool, `
		WITH filtered AS (
			SELECT e.* FROM crm_email_logs e
			LEFT JOIN crm_leads l ON l.id=e.lead_id
			LEFT JOIN crm_companies c ON c.id=l.company_id
			WHERE `+strings.Join(logWhere, " AND ")+`
		),
		opens AS (
			SELECT ev.email_log_id, count(*) AS total,
			       count(*) FILTER (WHERE ev.is_suspected_automated) AS automated,
			       bool_or(ev.is_suspected_automated) AS all_automated
			FROM crm_email_events ev WHERE ev.event_type='opened' GROUP BY ev.email_log_id
		),
		clicks AS (
			SELECT ev.email_log_id, count(*) AS total
			FROM crm_email_events ev WHERE ev.event_type='clicked' GROUP BY ev.email_log_id
		)
		SELECT f.campaign_id::text AS campaign_id, COALESCE(cp.name,'') AS campaign_name,
		       count(*) AS attempted,
		       count(*) FILTER (WHERE f.delivery_status='delivered') AS delivered,
		       count(*) FILTER (WHERE f.delivery_status='bounced' OR f.status='bounced') AS bounced,
		       count(*) FILTER (WHERE f.delivery_status='deferred') AS deferred,
		       count(*) FILTER (WHERE f.status='failed') AS failed,
		       count(*) FILTER (WHERE f.delivery_status='complained') AS complained,
		       count(*) FILTER (WHERE f.status='sent' AND f.delivery_status='accepted') AS sent_accepted_not_delivered,
		       COALESCE(sum(COALESCE(o.total,0)),0) AS total_opens,
		       count(*) FILTER (WHERE COALESCE(o.total,0) > 0) AS unique_opens,
		       count(*) FILTER (WHERE COALESCE(o.total,0) > 0 AND o.all_automated IS NOT TRUE) AS unique_opens_excluding_suspected,
		       COALESCE(sum(COALESCE(o.automated,0)),0) AS suspected_automated_opens,
		       COALESCE(sum(COALESCE(cl.total,0)),0) AS total_clicks,
		       count(*) FILTER (WHERE COALESCE(cl.total,0) > 0) AS unique_clicks,
		       count(*) FILTER (WHERE f.status='unsubscribed'
		           OR EXISTS (SELECT 1 FROM crm_unsubscribes u WHERE lower(u.email::text)=lower(f.to_email::text) AND COALESCE(u.reason,'') <> '')) AS unsubscribed
		FROM filtered f
		LEFT JOIN crm_campaigns cp ON cp.id=f.campaign_id
		LEFT JOIN opens o ON o.email_log_id=f.id
		LEFT JOIN clicks cl ON cl.email_log_id=f.id
		GROUP BY f.campaign_id, cp.name
		ORDER BY cp.name NULLS LAST`, logArgs...)
	if err != nil {
		a.fail(w, r, err)
		return
	}

	// Conversion / attribution filters.
	attrWhere := []string{"sa.status IN ('attributed','manual')", "sa.attributed_campaign_id IS NOT NULL"}
	attrArgs := []any{}
	addAttr := func(value any, clause string) {
		attrArgs = append(attrArgs, value)
		attrWhere = append(attrWhere, strings.ReplaceAll(clause, "?", "$"+strconv.Itoa(len(attrArgs))))
	}
	if f.CampaignID != "" {
		addAttr(f.CampaignID, "sa.attributed_campaign_id::text = ?")
	}
	if f.From != nil {
		addAttr(*f.From, "sa.signup_at >= ?")
	}
	if f.To != nil {
		addAttr(*f.To, "sa.signup_at < ?")
	}
	if f.City != "" {
		addAttr(f.City, "lower(c.city) = lower(?)")
	}
	if f.State != "" {
		addAttr(f.State, "lower(c.state) = lower(?)")
	}
	if f.Category != "" {
		addAttr(f.Category, "lower(c.business_category) = lower(?)")
	}
	if f.LeadStatus != "" {
		addAttr(f.LeadStatus, "l.status_code = ?")
	}
	if f.AssignedTo != "" {
		if f.AssignedTo == "unassigned" {
			attrWhere = append(attrWhere, "l.assigned_to IS NULL")
		} else {
			addAttr(f.AssignedTo, "l.assigned_to::text = ?")
		}
	}
	if f.CouponCampaignID != "" {
		addAttr(f.CouponCampaignID, "EXISTS (SELECT 1 FROM crm_coupon_redemptions r WHERE r.coupon_campaign_id::text = ? AND (r.lead_id=sa.lead_id OR r.tenant_id=sa.tenant_id))")
	}
	if f.PlanCode != "" {
		addAttr(f.PlanCode, "l.conversion_plan_code = ?")
	}
	convRows, err := queryMaps(r.Context(), a.pool, `
		SELECT sa.attributed_campaign_id::text AS campaign_id,
		       count(DISTINCT sa.id) AS signup_conversions,
		       count(DISTINCT sa.id) FILTER (WHERE EXISTS (
		           SELECT 1 FROM crm_campaign_conversions t WHERE t.attribution_id=sa.id AND t.conversion_type='trial')) AS trial_registrations,
		       count(DISTINCT cc.tenant_id) FILTER (WHERE cc.conversion_type='payment') AS paying_customers,
		       COALESCE(sum(CASE WHEN cc.conversion_type='payment' THEN cc.revenue ELSE 0 END),0)::float8 AS revenue_attributed,
		       count(DISTINCT sa.tenant_id) FILTER (WHERE EXISTS (
		           SELECT 1 FROM crm_coupon_redemptions r WHERE r.tenant_id=sa.tenant_id AND r.coupon_campaign_id IS NOT NULL AND r.payment_status='paid')) AS coupon_payers
		FROM crm_signup_attributions sa
		LEFT JOIN crm_leads l ON l.id=sa.lead_id
		LEFT JOIN crm_companies c ON c.id=l.company_id
		LEFT JOIN crm_campaign_conversions cc ON cc.attribution_id=sa.id
		WHERE `+strings.Join(attrWhere, " AND ")+`
		GROUP BY sa.attributed_campaign_id`, attrArgs...)
	if err != nil {
		a.fail(w, r, err)
		return
	}

	// Coupon metrics grouped by email campaign via assignment linkage.
	couponWhere := []string{"a.email_campaign_id IS NOT NULL"}
	couponArgs := []any{}
	addCoupon := func(value any, clause string) {
		couponArgs = append(couponArgs, value)
		couponWhere = append(couponWhere, strings.ReplaceAll(clause, "?", "$"+strconv.Itoa(len(couponArgs))))
	}
	if f.CampaignID != "" {
		addCoupon(f.CampaignID, "a.email_campaign_id::text = ?")
	}
	if f.CouponCampaignID != "" {
		addCoupon(f.CouponCampaignID, "a.coupon_campaign_id::text = ?")
	}
	if f.From != nil {
		addCoupon(*f.From, "a.assigned_at >= ?")
	}
	if f.To != nil {
		addCoupon(*f.To, "a.assigned_at < ?")
	}
	if f.City != "" {
		addCoupon(f.City, "lower(c.city) = lower(?)")
	}
	if f.State != "" {
		addCoupon(f.State, "lower(c.state) = lower(?)")
	}
	if f.Category != "" {
		addCoupon(f.Category, "lower(c.business_category) = lower(?)")
	}
	if f.LeadStatus != "" {
		addCoupon(f.LeadStatus, "l.status_code = ?")
	}
	if f.AssignedTo != "" {
		if f.AssignedTo == "unassigned" {
			couponWhere = append(couponWhere, "l.assigned_to IS NULL")
		} else {
			addCoupon(f.AssignedTo, "l.assigned_to::text = ?")
		}
	}
	if f.PlanCode != "" {
		addCoupon(f.PlanCode, "EXISTS (SELECT 1 FROM crm_coupon_redemptions rp WHERE rp.coupon_id=a.coupon_id AND rp.lead_id=a.lead_id AND rp.plan_code = ?)")
	}
	couponRows, err := queryMaps(r.Context(), a.pool, `
		SELECT a.email_campaign_id::text AS campaign_id,
		       count(*) AS coupon_assignments,
		       count(*) FILTER (WHERE a.emailed_at IS NOT NULL) AS coupons_emailed,
		       count(*) FILTER (WHERE a.clicked_at IS NOT NULL) AS coupons_viewed,
		       count(*) FILTER (WHERE a.applied_at IS NOT NULL OR a.status IN ('applied','redeemed')) AS coupons_applied,
		       count(*) FILTER (WHERE a.status='redeemed') AS coupon_redemptions,
		       COALESCE(sum(CASE WHEN a.status='redeemed' THEN 1 ELSE 0 END),0) AS coupon_redeemed_count
		FROM crm_coupon_assignments a
		JOIN crm_leads l ON l.id=a.lead_id
		JOIN crm_companies c ON c.id=l.company_id
		WHERE `+strings.Join(couponWhere, " AND ")+`
		GROUP BY a.email_campaign_id`, couponArgs...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	// Coupon payments/revenue grouped by assignment's email campaign.
	paymentWhere := []string{"a.email_campaign_id IS NOT NULL", "r.payment_status='paid'"}
	paymentArgs := []any{}
	addPayment := func(value any, clause string) {
		paymentArgs = append(paymentArgs, value)
		paymentWhere = append(paymentWhere, strings.ReplaceAll(clause, "?", "$"+strconv.Itoa(len(paymentArgs))))
	}
	if f.CampaignID != "" {
		addPayment(f.CampaignID, "a.email_campaign_id::text = ?")
	}
	if f.CouponCampaignID != "" {
		addPayment(f.CouponCampaignID, "r.coupon_campaign_id::text = ?")
	}
	if f.From != nil {
		addPayment(*f.From, "r.payment_completed_at >= ?")
	}
	if f.To != nil {
		addPayment(*f.To, "r.payment_completed_at < ?")
	}
	if f.City != "" {
		addPayment(f.City, "lower(c.city) = lower(?)")
	}
	if f.State != "" {
		addPayment(f.State, "lower(c.state) = lower(?)")
	}
	if f.Category != "" {
		addPayment(f.Category, "lower(c.business_category) = lower(?)")
	}
	if f.LeadStatus != "" {
		addPayment(f.LeadStatus, "l.status_code = ?")
	}
	if f.AssignedTo != "" {
		if f.AssignedTo == "unassigned" {
			paymentWhere = append(paymentWhere, "l.assigned_to IS NULL")
		} else {
			addPayment(f.AssignedTo, "l.assigned_to::text = ?")
		}
	}
	if f.PlanCode != "" {
		addPayment(f.PlanCode, "r.plan_code = ?")
	}
	paymentRows, err := queryMaps(r.Context(), a.pool, `
		SELECT a.email_campaign_id::text AS campaign_id,
		       count(*) AS successful_coupon_payments,
		       COALESCE(sum(r.final_price),0)::float8 AS coupon_payment_revenue
		FROM crm_coupon_redemptions r
		JOIN crm_coupon_assignments a ON a.coupon_id=r.coupon_id AND a.lead_id=r.lead_id
		LEFT JOIN crm_leads l ON l.id=r.lead_id
		LEFT JOIN crm_companies c ON c.id=l.company_id
		WHERE `+strings.Join(paymentWhere, " AND ")+`
		GROUP BY a.email_campaign_id`, paymentArgs...)
	if err != nil {
		a.fail(w, r, err)
		return
	}

	byCampaign := map[string]map[string]any{}
	ensure := func(campaignID string) map[string]any {
		if row, ok := byCampaign[campaignID]; ok {
			return row
		}
		row := map[string]any{"campaign_id": campaignID}
		byCampaign[campaignID] = row
		return row
	}
	for _, row := range emailRows {
		id := asString(row["campaign_id"])
		target := ensure(id)
		target["campaign_name"] = asString(row["campaign_name"])
		for k, v := range row {
			if k != "campaign_id" && k != "campaign_name" {
				target[k] = v
			}
		}
	}
	for _, row := range convRows {
		id := asString(row["campaign_id"])
		target := ensure(id)
		for k, v := range row {
			if k != "campaign_id" {
				target[k] = v
			}
		}
	}
	for _, row := range couponRows {
		id := asString(row["campaign_id"])
		target := ensure(id)
		for k, v := range row {
			if k != "campaign_id" {
				target[k] = v
			}
		}
	}
	for _, row := range paymentRows {
		id := asString(row["campaign_id"])
		target := ensure(id)
		for k, v := range row {
			if k != "campaign_id" {
				target[k] = v
			}
		}
	}
	// Fill campaign names for campaigns that only appear in conversion rows.
	names := map[string]string{}
	campaignRows, err := queryMaps(r.Context(), a.pool, `SELECT id::text AS id, name FROM crm_campaigns`)
	if err == nil {
		for _, row := range campaignRows {
			names[asString(row["id"])] = asString(row["name"])
		}
	}
	for id, row := range byCampaign {
		if _, ok := row["campaign_name"]; !ok {
			row["campaign_name"] = names[id]
		}
		finalizeCRMMetrics(row)
	}
	sortIDs := make([]string, 0, len(byCampaign))
	for id := range byCampaign {
		sortIDs = append(sortIDs, id)
	}
	// Deterministic order by campaign name then id.
	for i := 1; i < len(sortIDs); i++ {
		for j := i; j > 0; j-- {
			aName := asString(byCampaign[sortIDs[j]]["campaign_name"])
			bName := asString(byCampaign[sortIDs[j-1]]["campaign_name"])
			if aName < bName || (aName == bName && sortIDs[j] < sortIDs[j-1]) {
				sortIDs[j], sortIDs[j-1] = sortIDs[j-1], sortIDs[j]
			} else {
				break
			}
		}
	}
	campaigns := make([]map[string]any, 0, len(sortIDs))
	for _, id := range sortIDs {
		campaigns = append(campaigns, byCampaign[id])
	}

	// Sum summary across all filtered campaigns.
	sumKeys := []string{
		"attempted", "delivered", "bounced", "deferred", "failed", "complained",
		"sent_accepted_not_delivered", "total_opens", "unique_opens", "unique_opens_excluding_suspected",
		"suspected_automated_opens", "total_clicks", "unique_clicks", "unsubscribed",
		"signup_conversions", "trial_registrations", "paying_customers", "revenue_attributed", "coupon_payers",
		"coupon_assignments", "coupons_emailed", "coupons_viewed", "coupons_applied",
		"coupon_redemptions", "successful_coupon_payments", "coupon_payment_revenue",
	}
	summary := map[string]any{}
	for _, key := range sumKeys {
		sum := 0.0
		for _, row := range campaigns {
			sum += asFloat(row[key])
		}
		summary[key] = sum
	}
	finalizeCRMMetrics(summary)
	summary["average_revenue_per_signup"] = 0.0
	if asFloat(summary["signup_conversions"]) > 0 {
		summary["average_revenue_per_signup"] = round2(asFloat(summary["revenue_attributed"]) / asFloat(summary["signup_conversions"]))
	}
	writeData(w, http.StatusOK, map[string]any{
		"estimated_open_metrics": true,
		"open_metric_note":       "Open metrics are estimated from tracking pixels/provider events and may be affected by privacy proxies, image blocking and automated scanners. They are not definitive proof of reading.",
		"definitions": map[string]any{
			"attempted":                          "All CRM campaign email log rows in scope, including failed and queued rows.",
			"delivered":                          "Emails with provider-confirmed delivery; provider API acceptance alone is not delivery.",
			"delivery_rate":                      "delivered / attempted * 100",
			"delivery_failure_rate":              "(failed + bounced) / attempted * 100",
			"unique_open_rate":                   "unique opens / delivered * 100 (estimated; bounced/undeliverable excluded)",
			"unique_click_rate":                  "unique clicks / delivered * 100",
			"click_through_rate":                 "unique clicks / delivered * 100",
			"click_to_open_rate":                 "unique clicks / unique opens * 100 (estimated)",
			"unsubscribe_rate":                   "unsubscribed / delivered * 100",
			"campaign_conversion_rate":           "signup conversions / delivered * 100",
			"paying_conversion_rate":             "paying customers / signup conversions * 100",
			"average_revenue_per_converted_lead": "revenue attributed / paying customers",
		},
		"summary":   summary,
		"campaigns": campaigns,
	}, nil)
}

func (a *API) handleCRMListInternalNotifications(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT n.id::text AS id, n.user_id::text AS user_id, u.display_name AS user_name, u.email::text AS user_email,
		       n.lead_id::text AS lead_id, l.lead_number, c.name AS company_name,
		       n.kind, n.title, n.body, n.status, n.error, n.created_at, n.sent_at
		FROM crm_internal_notifications n
		JOIN users u ON u.id=n.user_id
		LEFT JOIN crm_leads l ON l.id=n.lead_id
		LEFT JOIN crm_companies c ON c.id=l.company_id
		ORDER BY n.created_at DESC LIMIT 200`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

var _ = context.Background
