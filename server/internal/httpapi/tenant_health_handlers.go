package httpapi

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/identity"
)

type tenantHealthRow struct {
	TenantID         string         `json:"tenant_id"`
	Slug             string         `json:"slug"`
	Name             string         `json:"name"`
	Status           string         `json:"status"`
	CreatedAt        time.Time      `json:"created_at"`
	Subscription     string         `json:"subscription_status"`
	TrialEnd         *time.Time     `json:"trial_end,omitempty"`
	PeriodEnd        *time.Time     `json:"period_end,omitempty"`
	OnboardingStatus string         `json:"onboarding_status"`
	LastActivityAt   time.Time      `json:"last_activity_at"`
	DaysInactive     int            `json:"days_inactive"`
	ActiveUsers      int            `json:"active_users"`
	Customers        int            `json:"customers"`
	Orders           int            `json:"orders"`
	Invoices         int            `json:"invoices"`
	Orders30         int            `json:"orders_30d"`
	GMV30            string         `json:"gmv_30d"`
	Score            int            `json:"score"`
	Band             string         `json:"band"`
	Components       map[string]int `json:"components"`
}

type tenantHealthSummary struct {
	Total    int `json:"total"`
	Healthy  int `json:"healthy"`
	Watch    int `json:"watch"`
	AtRisk   int `json:"at_risk"`
	Critical int `json:"critical"`
	Inactive int `json:"inactive"`
	AvgScore int `json:"avg_score"`
}

const tenantHealthQuery = `
	WITH latest_sub AS (
		SELECT DISTINCT ON (tenant_id) tenant_id, status, trial_end, period_end
		FROM subscriptions ORDER BY tenant_id, created_at DESC
	)
	SELECT t.id, t.slug, t.display_name, t.status, t.created_at,
	       COALESCE(s.status,''), s.trial_end, s.period_end,
	       COALESCE(op.status,'not_started'),
	       GREATEST(t.updated_at, COALESCE(op.updated_at,t.updated_at),
	         COALESCE((SELECT max(s.last_seen_at) FROM sessions s WHERE s.active_tenant_id=t.id), t.updated_at),
	         COALESCE((SELECT max(a.created_at) FROM audit_logs a WHERE a.tenant_id=t.id), t.updated_at),
	         COALESCE((SELECT max(o.created_at) FROM sales_orders o WHERE o.tenant_id=t.id), t.updated_at)),
	       (SELECT count(*) FROM tenant_memberships tm WHERE tm.tenant_id=t.id AND tm.status='active'),
	       (SELECT count(*) FROM customers c WHERE c.tenant_id=t.id),
	       (SELECT count(*) FROM sales_orders so WHERE so.tenant_id=t.id),
	       (SELECT count(*) FROM sales_invoices si WHERE si.tenant_id=t.id),
	       (SELECT count(*) FROM sales_orders so30 WHERE so30.tenant_id=t.id AND so30.received_date >= CURRENT_DATE-30),
	       COALESCE((SELECT sum(so31.grand_total) FROM sales_orders so31 WHERE so31.tenant_id=t.id AND so31.received_date >= CURRENT_DATE-30),0)::text
	FROM tenants t
	LEFT JOIN onboarding_progress op ON op.tenant_id=t.id
	LEFT JOIN latest_sub s ON s.tenant_id=t.id`

func (a *API) tenantHealthRows(r *http.Request) ([]tenantHealthRow, error) {
	rows, err := a.pool.Query(r.Context(), tenantHealthQuery+` ORDER BY t.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now()
	out := []tenantHealthRow{}
	for rows.Next() {
		var item tenantHealthRow
		if err := rows.Scan(&item.TenantID, &item.Slug, &item.Name, &item.Status, &item.CreatedAt,
			&item.Subscription, &item.TrialEnd, &item.PeriodEnd, &item.OnboardingStatus,
			&item.LastActivityAt, &item.ActiveUsers, &item.Customers, &item.Orders,
			&item.Invoices, &item.Orders30, &item.GMV30); err != nil {
			return nil, err
		}
		item.DaysInactive = int(now.Sub(item.LastActivityAt).Hours() / 24)
		if item.DaysInactive < 0 {
			item.DaysInactive = 0
		}
		item.Score, item.Band, item.Components = scoreTenantHealth(item)
		out = append(out, item)
	}
	return out, rows.Err()
}

func scoreTenantHealth(item tenantHealthRow) (int, string, map[string]int) {
	components := map[string]int{}
	switch {
	case item.DaysInactive <= 7:
		components["recency"] = 30
	case item.DaysInactive <= 14:
		components["recency"] = 22
	case item.DaysInactive <= 30:
		components["recency"] = 15
	case item.DaysInactive <= 60:
		components["recency"] = 8
	}
	switch item.OnboardingStatus {
	case "completed":
		components["onboarding"] = 20
	case "in_progress":
		components["onboarding"] = 10
	}
	if item.Customers > 0 {
		components["adoption"] += 7
	}
	if item.Orders > 0 {
		components["adoption"] += 7
	}
	if item.Invoices > 0 {
		components["adoption"] += 6
	}
	switch {
	case item.Orders30 >= 10:
		components["engagement"] = 20
	case item.Orders30 >= 3:
		components["engagement"] = 15
	case item.Orders30 >= 1:
		components["engagement"] = 10
	}
	switch item.Status {
	case "active":
		components["commercial"] = 10
	case "trial":
		components["commercial"] = 8
	case "pending_setup", "past_due":
		components["commercial"] = 3
	}
	score := 0
	for _, value := range components {
		score += value
	}
	band := "critical"
	switch {
	case score >= 75:
		band = "healthy"
	case score >= 50:
		band = "watch"
	case score >= 25:
		band = "at_risk"
	}
	return score, band, components
}

func (a *API) handlePlatformTenantHealth(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := a.tenantHealthRows(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	band := strings.TrimSpace(r.URL.Query().Get("band"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	filtered := make([]tenantHealthRow, 0, len(rows))
	summary := tenantHealthSummary{Total: len(rows)}
	totalScore := 0
	for _, item := range rows {
		totalScore += item.Score
		switch item.Band {
		case "healthy":
			summary.Healthy++
		case "watch":
			summary.Watch++
		case "at_risk":
			summary.AtRisk++
		default:
			summary.Critical++
		}
		if item.DaysInactive > 14 {
			summary.Inactive++
		}
		if (band == "" || item.Band == band) && (status == "" || item.Status == status) {
			filtered = append(filtered, item)
		}
	}
	if summary.Total > 0 {
		summary.AvgScore = totalScore / summary.Total
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].Score == filtered[j].Score {
			return filtered[i].DaysInactive > filtered[j].DaysInactive
		}
		return filtered[i].Score < filtered[j].Score
	})
	writeData(w, http.StatusOK, map[string]any{"summary": summary, "tenants": filtered}, nil)
}

func (a *API) handlePlatformTenantHealthDetail(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.tenantHealthRows(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for _, item := range rows {
		if item.TenantID == id {
			writeData(w, http.StatusOK, item, nil)
			return
		}
	}
	a.fail(w, r, errNotFound)
}

func (a *API) handlePlatformTenantFunnel(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	var total, onboarded, firstCustomer, firstOrder, firstInvoice, converted int
	err := a.pool.QueryRow(r.Context(), `
		SELECT
		  (SELECT count(*) FROM tenants),
		  (SELECT count(*) FROM onboarding_progress WHERE status='completed'),
		  (SELECT count(DISTINCT tenant_id) FROM customers),
		  (SELECT count(DISTINCT tenant_id) FROM sales_orders),
		  (SELECT count(DISTINCT tenant_id) FROM sales_invoices),
		  (SELECT count(*) FROM (
		     SELECT DISTINCT ON (tenant_id) tenant_id, status FROM subscriptions
		     ORDER BY tenant_id, created_at DESC
		   ) latest WHERE latest.status='active')`).
		Scan(&total, &onboarded, &firstCustomer, &firstOrder, &firstInvoice, &converted)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	stage := func(label string, count int) map[string]any {
		return map[string]any{"stage": label, "count": count,
			"percent_of_total": percentOf(count, total)}
	}
	stages := []map[string]any{
		stage("signed_up", total),
		stage("onboarding_completed", onboarded),
		stage("first_customer", firstCustomer),
		stage("first_order", firstOrder),
		stage("first_invoice", firstInvoice),
		stage("converted_subscription", converted),
	}
	writeData(w, http.StatusOK, map[string]any{"total": total, "stages": stages}, nil)
}

func percentOf(value, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(value) / float64(total) * 100
}
