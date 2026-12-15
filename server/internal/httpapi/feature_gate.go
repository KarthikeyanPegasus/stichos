package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/identity"
)

// featureRule maps a request path prefix to a plan module entitlement. Rules
// are evaluated in order; the first match wins.
type featureRule struct {
	prefix     string
	feature    string
	unsafeOnly bool
}

var featureRules = []featureRule{
	// Procurement and materials planning (Growth+).
	{prefix: "/api/v1/procurement", feature: "module.procurement"},
	{prefix: "/api/v1/purchase-requisitions", feature: "module.procurement"},
	{prefix: "/api/v1/purchase-orders", feature: "module.procurement"},
	{prefix: "/api/v1/purchase-returns", feature: "module.procurement"},
	{prefix: "/api/v1/rfqs", feature: "module.procurement"},
	{prefix: "/api/v1/goods-receipts", feature: "module.procurement"},
	{prefix: "/api/v1/supplier-bills", feature: "module.procurement"},
	{prefix: "/api/v1/supplier-payments", feature: "module.procurement"},
	{prefix: "/api/v1/supplier-debit-notes", feature: "module.procurement"},
	{prefix: "/api/v1/suppliers", feature: "module.procurement"},
	{prefix: "/api/v1/boms", feature: "module.procurement"},
	{prefix: "/api/v1/landed-costs", feature: "module.procurement"},

	// Planning, capacity and advanced analytics (Growth+).
	{prefix: "/api/v1/planning", feature: "module.planning"},
	{prefix: "/api/v1/production/capacity", feature: "module.planning"},
	{prefix: "/api/v1/custom-reports", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/profitability", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/anomalies", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/buyer-cohorts", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/sales-performance", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/cash-flow", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/fx-gain-loss", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/plan-actual", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/production-at-risk", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/landed-cost", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/material-consumption", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/labour", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/shortage", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/machine-utilisation", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/supplier-scorecards", feature: "module.advanced_reports"},
	{prefix: "/api/v1/reports/data-quality", feature: "module.advanced_reports"},

	// Workforce, attendance and payroll (Growth+).
	{prefix: "/api/v1/workers", feature: "module.workforce"},
	{prefix: "/api/v1/payroll", feature: "module.workforce"},
	{prefix: "/api/v1/attendance", feature: "module.workforce"},
	{prefix: "/api/v1/skills", feature: "module.workforce"},
	{prefix: "/api/v1/contractor-outputs", feature: "module.workforce"},
	{prefix: "/api/v1/contractor-settlements", feature: "module.workforce"},
	{prefix: "/api/v1/contractors", feature: "module.workforce"},
	{prefix: "/api/v1/settings/working-hours", feature: "module.workforce"},
	{prefix: "/api/v1/settings/holidays", feature: "module.workforce"},
	{prefix: "/api/v1/settings/leave-types", feature: "module.workforce"},
	{prefix: "/api/v1/settings/worker-leaves", feature: "module.workforce"},
	{prefix: "/api/v1/settings/shifts", feature: "module.workforce"},

	// Machines and maintenance (Growth+).
	{prefix: "/api/v1/machines", feature: "module.machines"},
	{prefix: "/api/v1/maintenance", feature: "module.machines"},
	{prefix: "/api/v1/work-centers", feature: "module.machines"},

	// Quality, rework and returns (Growth+).
	{prefix: "/api/v1/qc", feature: "module.quality"},
	{prefix: "/api/v1/quality", feature: "module.quality"},
	{prefix: "/api/v1/rework-orders", feature: "module.quality"},
	{prefix: "/api/v1/defects", feature: "module.quality"},
	{prefix: "/api/v1/customer-complaints", feature: "module.quality"},
	{prefix: "/api/v1/customer-returns", feature: "module.quality"},

	// Buyer storefront configuration (Growth+).
	{prefix: "/api/v1/settings/storefront", feature: "module.storefront"},

	// Integrations and inbound channels (Growth+).
	{prefix: "/api/v1/settings/integrations", feature: "module.integrations"},
	{prefix: "/api/v1/inbound-channels", feature: "module.integrations"},

	// API, MCP and webhooks (Enterprise).
	{prefix: "/api/v1/mcp", feature: "module.api"},
	{prefix: "/api/v1/settings/api-keys", feature: "module.api"},
	{prefix: "/api/v1/webhook-subscriptions", feature: "module.api"},

	// Custom role administration (Enterprise). Read-only role listing stays
	// available so starter teams can still assign built-in roles.
	{prefix: "/api/v1/roles", feature: "module.custom_roles", unsafeOnly: true},

	// Compliance and data-subject workflows (Enterprise).
	{prefix: "/api/v1/compliance", feature: "module.compliance"},
}

func routeFeature(method, path string) string {
	method = strings.ToUpper(method)
	for _, rule := range featureRules {
		if !strings.HasPrefix(path, rule.prefix) {
			continue
		}
		if rule.unsafeOnly && (method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions) {
			continue
		}
		return rule.feature
	}
	// Product BOM endpoints live under /api/v1/products/{id}/boms.
	if strings.HasPrefix(path, "/api/v1/products/") && strings.Contains(path, "/boms") {
		return "module.procurement"
	}
	return ""
}

// featureAllowed reports whether the tenant's current plan enables a module.
// Unknown features default to allowed so new capabilities are not blocked by
// mistake until an operator configures them.
func (a *API) featureAllowed(ctx context.Context, tenantID, feature string) (bool, error) {
	var enabled bool
	err := a.pool.QueryRow(ctx, `
		SELECT pe.enabled
		FROM subscriptions s
		JOIN plan_entitlements pe ON pe.plan_id = s.plan_id
		WHERE s.tenant_id = $1 AND pe.feature_key = $2
		ORDER BY s.created_at DESC LIMIT 1`, tenantID, feature).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return enabled, nil
}

// gateFeature enforces the plan module for the current request. It returns
// false after writing a response when the module is not included in the plan.
func (a *API) gateFeature(w http.ResponseWriter, r *http.Request, p identity.Principal) bool {
	if p.ActiveTenant == nil || p.PlatformAdmin {
		return true
	}
	feature := routeFeature(r.Method, r.URL.Path)
	if feature == "" {
		return true
	}
	allowed, err := a.featureAllowed(r.Context(), p.ActiveTenant.ID, feature)
	if err != nil {
		a.fail(w, r, err)
		return false
	}
	if !allowed {
		writeError(w, r, http.StatusPaymentRequired, "FEATURE_DISABLED",
			"This feature is not included in your current plan. Upgrade in Settings → Plan to continue.")
		return false
	}
	return true
}
