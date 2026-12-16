package httpapi

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleCRMOverview(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	f := parseLeadFilter(r)
	where, args := leadWhere(f, 1)

	var kpi map[string]any
	row, err := queryOneMap(r.Context(), a.pool, `
		SELECT
			count(*) AS total_leads,
			count(*) FILTER (WHERE l.created_at >= date_trunc('month', now())) AS new_leads_this_month,
			count(*) FILTER (WHERE l.qualification_label IN ('excellent_fit','good_fit')) AS qualified_leads,
			count(*) FILTER (WHERE lower(COALESCE(l.discovery_verified->>'uses_excel','')) IN ('true','yes','1')
			                   AND lower(COALESCE(l.discovery->>'uses_excel','')) IN ('true','yes','1')) AS leads_using_excel,
			count(*) FILTER (
				WHERE (lower(COALESCE(l.discovery_verified->>'uses_excel','')) IN ('true','yes','1')
				       AND lower(COALESCE(l.discovery->>'uses_excel','')) IN ('true','yes','1'))
				   OR (lower(COALESCE(l.discovery_verified->>'uses_paper','')) IN ('true','yes','1')
				       AND lower(COALESCE(l.discovery->>'uses_paper','')) IN ('true','yes','1'))
				   OR (lower(COALESCE(l.discovery_verified->>'uses_manual','')) IN ('true','yes','1')
				       AND lower(COALESCE(l.discovery->>'uses_manual','')) IN ('true','yes','1'))
			) AS leads_using_manual_processes,
			count(*) FILTER (WHERE l.status_code='trial_offered' AND l.converted_at IS NULL) AS trials_active,
			count(*) FILTER (WHERE l.converted_at IS NOT NULL) AS converted_customers,
			count(*) FILTER (WHERE l.status_code IN ('lost','not_interested')) AS lost_leads,
			COALESCE(sum(l.subscription_value) FILTER (WHERE l.converted_at IS NOT NULL), 0)::float8 AS revenue_attributed,
			COALESCE(avg(EXTRACT(EPOCH FROM (l.converted_at - l.created_at))/86400)
			         FILTER (WHERE l.converted_at IS NOT NULL), 0)::float8 AS avg_time_to_conversion_days
		FROM crm_leads l
		JOIN crm_companies c ON c.id=l.company_id
		JOIN crm_pipeline_stages s ON s.code=l.status_code
		WHERE `+where, args...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	kpi = row
	total := asInt(row["total_leads"])
	converted := asInt(row["converted_customers"])
	rate := 0.0
	if total > 0 {
		rate = float64(converted) / float64(total) * 100
	}
	kpi["conversion_rate"] = round2(rate)
	kpi["revenue_attributed"] = round2(asFloat(row["revenue_attributed"]))
	kpi["avg_time_to_conversion_days"] = round2(asFloat(row["avg_time_to_conversion_days"]))

	var demosMeetingScheduled, offersSent, dueToday, overdue int
	if err := a.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM crm_meetings m
		JOIN crm_leads l ON l.id=m.lead_id
		JOIN crm_companies c ON c.id=l.company_id
		JOIN crm_pipeline_stages s ON s.code=l.status_code
		WHERE m.status='scheduled' AND `+where, args...).Scan(&demosMeetingScheduled); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM crm_offers o
		JOIN crm_leads l ON l.id=o.lead_id
		JOIN crm_companies c ON c.id=l.company_id
		JOIN crm_pipeline_stages s ON s.code=l.status_code
		WHERE o.status <> 'draft' AND `+where, args...).Scan(&offersSent); err != nil {
		a.fail(w, r, err)
		return
	}
	settings, _ := loadCRMSettings(r.Context(), a.pool)
	tz := settingString(settings, "timezone", crm.DefaultTimezone)
	if err := a.pool.QueryRow(r.Context(), `
		SELECT
			count(*) FILTER (WHERE (f.due_at AT TIME ZONE $`+itoa(len(args)+1)+`)::date = (now() AT TIME ZONE $`+itoa(len(args)+1)+`)::date),
			count(*) FILTER (WHERE f.due_at < now())
		FROM crm_follow_up_tasks f
		JOIN crm_leads l ON l.id=f.lead_id
		JOIN crm_companies c ON c.id=l.company_id
		JOIN crm_pipeline_stages s ON s.code=l.status_code
		WHERE f.status='open' AND `+where, append(append([]any{}, args...), tz)...).Scan(&dueToday, &overdue); err != nil {
		a.fail(w, r, err)
		return
	}
	kpi["demos_scheduled"] = demosMeetingScheduled
	kpi["offers_sent"] = offersSent
	kpi["followups_due_today"] = dueToday
	kpi["overdue_followups"] = overdue

	emailMetrics, err := queryOneMap(r.Context(), a.pool, `
		SELECT
			count(*) FILTER (WHERE status='sent') AS sent,
			count(*) FILTER (WHERE status='failed') AS failed,
			count(*) FILTER (WHERE status='bounced') AS bounced,
			count(*) FILTER (WHERE status='suppressed') AS suppressed,
			count(*) FILTER (WHERE delivered_at IS NOT NULL) AS delivered
		FROM crm_email_logs`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	sentCount := asInt(emailMetrics["sent"])
	bouncedCount := asInt(emailMetrics["bounced"])
	bounceRate := 0.0
	if sentCount+bouncedCount > 0 {
		bounceRate = float64(bouncedCount) / float64(sentCount+bouncedCount) * 100
	}
	emailMetrics["bounce_rate"] = round2(bounceRate)

	// Breakdowns apply filters except the dimension being grouped.
	byCity := []map[string]any{}
	{
		f2 := f
		f2.City = ""
		w2, a2 := leadWhere(f2, 1)
		if byCity, err = queryMaps(r.Context(), a.pool, `
			SELECT COALESCE(NULLIF(c.city,''), 'Unknown') AS city, count(*) AS count
			FROM crm_leads l JOIN crm_companies c ON c.id=l.company_id
			JOIN crm_pipeline_stages s ON s.code=l.status_code
			WHERE `+w2+` GROUP BY 1 ORDER BY count DESC, city LIMIT 25`, a2...); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	byIndustry := []map[string]any{}
	{
		f2 := f
		f2.Category = ""
		w2, a2 := leadWhere(f2, 1)
		if byIndustry, err = queryMaps(r.Context(), a.pool, `
			SELECT COALESCE(NULLIF(c.business_category,''), 'Unknown') AS business_category, count(*) AS count
			FROM crm_leads l JOIN crm_companies c ON c.id=l.company_id
			JOIN crm_pipeline_stages s ON s.code=l.status_code
			WHERE `+w2+` GROUP BY 1 ORDER BY count DESC, business_category LIMIT 25`, a2...); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	byStage := []map[string]any{}
	{
		f2 := f
		f2.Status = ""
		w2, a2 := leadWhere(f2, 1)
		if byStage, err = queryMaps(r.Context(), a.pool, `
			SELECT l.status_code AS code, s.name, s.sort_order, count(*) AS count
			FROM crm_leads l JOIN crm_companies c ON c.id=l.company_id
			JOIN crm_pipeline_stages s ON s.code=l.status_code
			WHERE `+w2+` GROUP BY l.status_code, s.name, s.sort_order ORDER BY s.sort_order`, a2...); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	byMonth, err := queryMaps(r.Context(), a.pool, `
		SELECT to_char(date_trunc('month', l.created_at), 'YYYY-MM') AS month,
		       count(*) AS leads,
		       count(*) FILTER (WHERE l.converted_at IS NOT NULL) AS converted
		FROM crm_leads l JOIN crm_companies c ON c.id=l.company_id
		JOIN crm_pipeline_stages s ON s.code=l.status_code
		WHERE `+where+` AND l.created_at >= date_trunc('month', now()) - interval '5 months'
		GROUP BY 1 ORDER BY 1`, args...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"kpis": kpi, "email_metrics": emailMetrics,
		"leads_by_city": byCity, "leads_by_industry": byIndustry,
		"leads_by_stage": byStage, "leads_by_month": byMonth,
	}, nil)
}

func (a *API) handleCRMFilterOptions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	cities, err := queryMaps(r.Context(), a.pool, `
		SELECT DISTINCT city FROM crm_companies WHERE city IS NOT NULL AND city <> '' ORDER BY city`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	states, err := queryMaps(r.Context(), a.pool, `
		SELECT DISTINCT state FROM crm_companies WHERE state IS NOT NULL AND state <> '' ORDER BY state`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	categories, err := queryMaps(r.Context(), a.pool, `
		SELECT DISTINCT business_category FROM crm_companies
		WHERE business_category IS NOT NULL AND business_category <> '' ORDER BY business_category`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	sources, err := queryMaps(r.Context(), a.pool, `
		SELECT DISTINCT source FROM crm_leads WHERE source IS NOT NULL AND source <> '' ORDER BY source`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	stages, err := queryMaps(r.Context(), a.pool, `
		SELECT code, name FROM crm_pipeline_stages WHERE active ORDER BY sort_order`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	reps, err := queryMaps(r.Context(), a.pool, `
		SELECT u.id::text AS id, u.display_name, u.email::text AS email
		FROM users u
		WHERE u.status='active' AND (u.id IN (SELECT user_id FROM platform_admins)
		      OR u.id IN (SELECT assigned_to FROM crm_leads WHERE assigned_to IS NOT NULL))
		ORDER BY u.display_name LIMIT 200`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenants, err := queryMaps(r.Context(), a.pool, `
		SELECT t.id::text AS id, t.display_name AS name, t.slug, t.status,
		       (SELECT pl.code FROM subscriptions s JOIN plans pl ON pl.id=s.plan_id
		        WHERE s.tenant_id=t.id ORDER BY s.created_at DESC LIMIT 1) AS plan_code,
		       (SELECT pl.name FROM subscriptions s JOIN plans pl ON pl.id=s.plan_id
		        WHERE s.tenant_id=t.id ORDER BY s.created_at DESC LIMIT 1) AS plan_name,
		       (SELECT s.status FROM subscriptions s WHERE s.tenant_id=t.id ORDER BY s.created_at DESC LIMIT 1) AS subscription_status
		FROM tenants t ORDER BY t.created_at DESC LIMIT 500`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	plans, err := queryMaps(r.Context(), a.pool, `
		SELECT code, name, price::float8 AS price, billing_interval FROM plans WHERE status='active' ORDER BY price`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"cities": cities, "states": states, "business_categories": categories,
		"sources": sources, "stages": stages, "representatives": reps,
		"tenants": tenants, "plans": plans,
	}, nil)
}

func (a *API) handleCRMExportLeads(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	f := parseLeadFilter(r)
	where, args := leadWhere(f, 1)
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT l.lead_number, c.name AS company_name, l.contact_name, l.designation,
		       l.email::text AS email, l.phone, l.whatsapp, c.website, c.city, c.state, c.country,
		       c.business_category, c.company_size, c.employee_count, l.source, l.source_url,
		       l.original_lead_score, l.current_lead_score, l.score_source, l.manual_score,
		       l.status_code, s.name AS status_name, l.priority, l.qualification_label,
		       u.display_name AS assigned_to, l.last_contacted_at, l.next_follow_up_at,
		       l.converted_at, l.conversion_plan_name, l.subscription_value::float8 AS subscription_value,
		       l.payment_status, l.acquisition_source, l.created_at, l.notes
		FROM crm_leads l JOIN crm_companies c ON c.id=l.company_id
		JOIN crm_pipeline_stages s ON s.code=l.status_code
		LEFT JOIN users u ON u.id=l.assigned_to
		WHERE `+where+` ORDER BY l.created_at DESC LIMIT 20000`, args...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	headers := []string{
		"lead_number", "company_name", "contact_name", "designation", "email", "phone", "whatsapp",
		"website", "city", "state", "country", "business_category", "company_size", "employee_count",
		"source", "source_url", "original_lead_score", "current_lead_score", "score_source",
		"status_code", "status_name", "priority", "qualification_label", "assigned_to",
		"last_contacted_at", "next_follow_up_at", "converted_at", "conversion_plan_name",
		"subscription_value", "payment_status", "acquisition_source", "created_at", "notes",
	}
	dataRow := func(row map[string]any) []string {
		out := make([]string, len(headers))
		for i, h := range headers {
			v := row[h]
			if v == nil {
				out[i] = ""
			} else {
				out[i] = fmt.Sprintf("%v", v)
			}
		}
		return out
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "xlsx" {
		book := excelize.NewFile()
		sheet := book.GetSheetName(0)
		headerVals := make([]any, len(headers))
		for i, h := range headers {
			headerVals[i] = h
		}
		_ = book.SetSheetRow(sheet, "A1", &headerVals)
		for i, row := range rows {
			vals := dataRow(row)
			rowVals := make([]any, len(vals))
			for j, v := range vals {
				rowVals[j] = v
			}
			cell, _ := excelize.CoordinatesToCellName(1, i+2)
			_ = book.SetSheetRow(sheet, cell, &rowVals)
		}
		buf, err := book.WriteToBuffer()
		_ = book.Close()
		if err != nil {
			a.fail(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", `attachment; filename="sewio-crm-leads.xlsx"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(buf.Bytes())
		return
	}
	buf := &bytes.Buffer{}
	writer := csv.NewWriter(buf)
	_ = writer.Write(headers)
	for _, row := range rows {
		_ = writer.Write(dataRow(row))
	}
	writer.Flush()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="sewio-crm-leads.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func (a *API) handleCRMListAuditLogs(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	limit := 200
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT a.id::text AS id, a.action, a.entity_type, a.entity_id::text AS entity_id,
		       a.actor_user_id::text AS actor_user_id, u.display_name AS actor_name,
		       a.before_json, a.after_json, a.reason, a.metadata, a.created_at
		FROM audit_logs a LEFT JOIN users u ON u.id=a.actor_user_id
		WHERE a.action LIKE 'crm.%'
		ORDER BY a.created_at DESC LIMIT $1`, limit)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}
