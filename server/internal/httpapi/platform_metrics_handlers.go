package httpapi

import (
	"net/http"
	"time"

	"github.com/sewio/sewio/internal/identity"
	"github.com/shopspring/decimal"
)

// handlePlatformMetrics returns cross-tenant business metrics for the super
// admin console: growth, churn, order volume, MRR and plan/tenant breakdowns.
func (a *API) handlePlatformMetrics(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}

	cacheKey := "platform:metrics"
	if a.serveCached(w, r, cacheKey) {
		return
	}

	var (
		tenants, pendingSetup, trial, activeTenants, atRisk int
		users, locations, customers, orders                 int
		gmv, gmv30                                          string
		orders30Count, new30Count, prevNew30Count           int
	)
	err := a.pool.QueryRow(r.Context(), `
		SELECT
			(SELECT count(*) FROM tenants),
			(SELECT count(*) FROM tenants WHERE status = 'pending_setup'),
			(SELECT count(*) FROM tenants WHERE status = 'trial'),
			(SELECT count(*) FROM tenants WHERE status = 'active'),
			(SELECT count(*) FROM tenants WHERE status IN ('past_due','suspended','closed')),
			(SELECT count(*) FROM tenant_memberships WHERE status = 'active'),
			(SELECT count(*) FROM tenant_locations),
			(SELECT count(*) FROM customers),
			(SELECT count(*) FROM sales_orders),
			(SELECT COALESCE(sum(grand_total),0)::text FROM sales_orders),
			(SELECT COALESCE(sum(grand_total),0)::text FROM sales_orders
				WHERE received_date >= CURRENT_DATE - INTERVAL '30 days'),
			(SELECT count(*) FROM sales_orders
				WHERE received_date >= CURRENT_DATE - INTERVAL '30 days'),
			(SELECT count(*) FROM tenants WHERE created_at >= now() - INTERVAL '30 days'),
			(SELECT count(*) FROM tenants WHERE created_at >= now() - INTERVAL '60 days'
				AND created_at < now() - INTERVAL '30 days')`,
	).Scan(&tenants, &pendingSetup, &trial, &activeTenants, &atRisk, &users, &locations, &customers,
		&orders, &gmv, &gmv30, &orders30Count, &new30Count, &prevNew30Count)
	if err != nil {
		a.fail(w, r, err)
		return
	}

	var churned30 int
	_ = a.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM (
			SELECT DISTINCT ON (s.tenant_id) s.tenant_id, s.status, s.updated_at
			FROM subscriptions s ORDER BY s.tenant_id, s.created_at DESC
		) latest
		WHERE latest.status IN ('cancelled','expired')
		  AND latest.updated_at >= now() - INTERVAL '30 days'`).Scan(&churned30)

	var mrr string
	_ = a.pool.QueryRow(r.Context(), `
		SELECT COALESCE(sum(CASE WHEN p.billing_interval = 'yearly' THEN p.price / 12 ELSE p.price END),0)::text
		FROM (
			SELECT DISTINCT ON (tenant_id) tenant_id, plan_id, status
			FROM subscriptions ORDER BY tenant_id, created_at DESC
		) latest
		JOIN plans p ON p.id = latest.plan_id
		WHERE latest.status = 'active'`).Scan(&mrr)

	growthRate := 0.0
	if prevNew30Count > 0 {
		growthRate = float64(new30Count-prevNew30Count) / float64(prevNew30Count) * 100
	}
	churnBase := tenants - new30Count
	if churnBase < 1 {
		churnBase = tenants
	}
	churnRate := 0.0
	if churnBase > 0 {
		churnRate = float64(churned30) / float64(churnBase) * 100
	}

	type monthPoint struct {
		Month          string `json:"month"`
		NewTenants     int    `json:"new_tenants"`
		ChurnedTenants int    `json:"churned_tenants"`
		Orders         int    `json:"orders"`
		GMV            string `json:"gmv"`
	}
	series := []monthPoint{}
	rows, err := a.pool.Query(r.Context(), `
		WITH months AS (
			SELECT generate_series(
				date_trunc('month', CURRENT_DATE) - INTERVAL '11 months',
				date_trunc('month', CURRENT_DATE),
				INTERVAL '1 month') AS m
		), latest AS (
			SELECT DISTINCT ON (s.tenant_id) s.tenant_id, s.status, s.updated_at
			FROM subscriptions s ORDER BY s.tenant_id, s.created_at DESC
		)
		SELECT to_char(m, 'YYYY-MM'),
		       (SELECT count(*) FROM tenants t WHERE date_trunc('month', t.created_at) = m),
		       (SELECT count(*) FROM latest l
		          WHERE l.status IN ('cancelled','expired') AND date_trunc('month', l.updated_at) = m),
		       (SELECT count(*) FROM sales_orders o WHERE date_trunc('month', o.received_date) = m),
		       (SELECT COALESCE(sum(o.grand_total),0)::text FROM sales_orders o
		          WHERE date_trunc('month', o.received_date) = m)
		FROM months ORDER BY m`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for rows.Next() {
		var point monthPoint
		if err := rows.Scan(&point.Month, &point.NewTenants, &point.ChurnedTenants, &point.Orders, &point.GMV); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		point.GMV = moneyString(decimal.RequireFromString(point.GMV))
		series = append(series, point)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}

	type planStat struct {
		Code            string `json:"code"`
		Name            string `json:"name"`
		Price           string `json:"price"`
		Currency        string `json:"currency"`
		BillingInterval string `json:"billing_interval"`
		Status          string `json:"status"`
		Tenants         int    `json:"tenants"`
		Users           int    `json:"users"`
		Locations       int    `json:"locations"`
	}
	plans := []planStat{}
	planRows, err := a.pool.Query(r.Context(), `
		WITH latest AS (
			SELECT DISTINCT ON (s.tenant_id) s.tenant_id, s.plan_id
			FROM subscriptions s ORDER BY s.tenant_id, s.created_at DESC
		)
		SELECT p.code, p.name, p.price::text, p.currency, p.billing_interval, p.status,
		       count(l.tenant_id),
		       (SELECT count(*) FROM tenant_memberships tm
		          JOIN latest l2 ON l2.tenant_id = tm.tenant_id
		          WHERE l2.plan_id = p.id AND tm.status = 'active'),
		       (SELECT count(*) FROM tenant_locations tl
		          JOIN latest l3 ON l3.tenant_id = tl.tenant_id
		          WHERE l3.plan_id = p.id)
		FROM plans p
		LEFT JOIN latest l ON l.plan_id = p.id
		GROUP BY p.id
		ORDER BY p.price`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for planRows.Next() {
		var row planStat
		if err := planRows.Scan(&row.Code, &row.Name, &row.Price, &row.Currency, &row.BillingInterval,
			&row.Status, &row.Tenants, &row.Users, &row.Locations); err != nil {
			planRows.Close()
			a.fail(w, r, err)
			return
		}
		plans = append(plans, row)
	}
	planRows.Close()

	type tenantStat struct {
		ID        string    `json:"id"`
		Name      string    `json:"name"`
		Slug      string    `json:"slug"`
		Plan      string    `json:"plan"`
		Status    string    `json:"status"`
		Orders    int       `json:"orders"`
		GMV       string    `json:"gmv"`
		Users     int       `json:"users"`
		Locations int       `json:"locations"`
		CreatedAt time.Time `json:"created_at"`
	}
	readTenantStats := func(query string, args ...any) ([]tenantStat, error) {
		out := []tenantStat{}
		rs, err := a.pool.Query(r.Context(), query, args...)
		if err != nil {
			return nil, err
		}
		defer rs.Close()
		for rs.Next() {
			var t tenantStat
			var gmv string
			if err := rs.Scan(&t.ID, &t.Name, &t.Slug, &t.Plan, &t.Status, &t.Orders, &gmv,
				&t.Users, &t.Locations, &t.CreatedAt); err != nil {
				return nil, err
			}
			t.GMV = moneyString(decimal.RequireFromString(gmv))
			out = append(out, t)
		}
		return out, rs.Err()
	}
	tenantQuery := `
		SELECT t.id, t.display_name, t.slug,
		       COALESCE((SELECT pl.name FROM subscriptions s JOIN plans pl ON pl.id = s.plan_id
		           WHERE s.tenant_id = t.id ORDER BY s.created_at DESC LIMIT 1), '—'),
		       t.status,
		       (SELECT count(*) FROM sales_orders o WHERE o.tenant_id = t.id),
		       (SELECT COALESCE(sum(o.grand_total),0)::text FROM sales_orders o WHERE o.tenant_id = t.id),
		       (SELECT count(*) FROM tenant_memberships tm WHERE tm.tenant_id = t.id AND tm.status = 'active'),
		       (SELECT count(*) FROM tenant_locations tl WHERE tl.tenant_id = t.id),
		       t.created_at
		FROM tenants t`
	topTenants, err := readTenantStats(tenantQuery + ` ORDER BY 7 DESC, 6 DESC LIMIT 8`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	recentTenants, err := readTenantStats(tenantQuery + ` ORDER BY t.created_at DESC LIMIT 6`)
	if err != nil {
		a.fail(w, r, err)
		return
	}

	a.writeCachedJSON(w, r, cacheKey, http.StatusOK, map[string]any{
		"totals": map[string]any{"tenants": tenants,
			"pending_setup":        pendingSetup,
			"trial":                trial,
			"active":               activeTenants,
			"at_risk":              atRisk,
			"users":                users,
			"locations":            locations,
			"customers":            customers,
			"orders":               orders,
			"gmv":                  moneyString(decimal.RequireFromString(gmv)),
			"orders_30d":           orders30Count,
			"gmv_30d":              moneyString(decimal.RequireFromString(gmv30)),
			"new_tenants_30d":      new30Count,
			"prev_new_tenants_30d": prevNew30Count,
			"churned_30d":          churned30,
			"growth_rate":          growthRate,
			"churn_rate":           churnRate,
			"mrr":                  moneyString(decimal.RequireFromString(mrr)),
			"arr":                  moneyString(decimal.RequireFromString(mrr).Mul(decimal.NewFromInt(12))),
		},
		"series":         series,
		"plans":          plans,
		"top_tenants":    topTenants,
		"recent_tenants": recentTenants,
	}, nil)
}
