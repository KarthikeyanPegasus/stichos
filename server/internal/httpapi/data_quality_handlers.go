package httpapi

import (
	"context"
	"net/http"

	"github.com/sewio/sewio/internal/identity"
)

type dataQualityIssue struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

type dataQualityCheck struct {
	Key         string             `json:"key"`
	Label       string             `json:"label"`
	Description string             `json:"description"`
	Severity    string             `json:"severity"`
	Count       int                `json:"count"`
	Sample      []dataQualityIssue `json:"sample"`
}

func (a *API) runDataQualityCheck(ctx context.Context, tenantID, key, label, description, severity, countSQL, sampleSQL string) dataQualityCheck {
	check := dataQualityCheck{Key: key, Label: label, Description: description,
		Severity: severity, Sample: []dataQualityIssue{}}
	_ = a.pool.QueryRow(ctx, countSQL, tenantID).Scan(&check.Count)
	rows, err := a.pool.Query(ctx, sampleSQL, tenantID)
	if err != nil {
		return check
	}
	defer rows.Close()
	for rows.Next() {
		var issue dataQualityIssue
		if err := rows.Scan(&issue.ID, &issue.Label, &issue.Detail); err != nil {
			return check
		}
		check.Sample = append(check.Sample, issue)
	}
	return check
}

func (a *API) handleDataQualityReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	tenantID := p.ActiveTenant.ID
	ctx := r.Context()
	checks := []dataQualityCheck{
		a.runDataQualityCheck(ctx, tenantID, "customers_no_gstin",
			"Business customers without GSTIN", "GST cannot be applied correctly to these customers.", "warning",
			`SELECT count(*) FROM customers WHERE tenant_id=$1 AND status='active'
			   AND customer_type='business' AND (gstin IS NULL OR gstin='')`,
			`SELECT id::text, name, COALESCE(code,'') FROM customers
			 WHERE tenant_id=$1 AND status='active' AND customer_type='business'
			   AND (gstin IS NULL OR gstin='') ORDER BY name LIMIT 5`),
		a.runDataQualityCheck(ctx, tenantID, "customers_no_contact",
			"Customers without email or phone", "Order updates and confirmations cannot reach them.", "warning",
			`SELECT count(*) FROM customers WHERE tenant_id=$1 AND status='active'
			   AND email IS NULL AND phone IS NULL`,
			`SELECT id::text, name, COALESCE(code,'') FROM customers
			 WHERE tenant_id=$1 AND status='active' AND email IS NULL AND phone IS NULL
			 ORDER BY name LIMIT 5`),
		a.runDataQualityCheck(ctx, tenantID, "products_no_unit",
			"Products without a base unit", "Quantities and tax lines need a unit of measure.", "warning",
			`SELECT count(*) FROM products WHERE tenant_id=$1 AND status='active' AND base_unit_id IS NULL`,
			`SELECT id::text, name, sku FROM products
			 WHERE tenant_id=$1 AND status='active' AND base_unit_id IS NULL ORDER BY name LIMIT 5`),
		a.runDataQualityCheck(ctx, tenantID, "products_no_price",
			"Products without a sale price", "Quotes and storefront prices will be zero.", "warning",
			`SELECT count(*) FROM products WHERE tenant_id=$1 AND status='active'
			   AND (default_sale_rate IS NULL OR default_sale_rate <= 0)`,
			`SELECT id::text, name, sku FROM products
			 WHERE tenant_id=$1 AND status='active' AND (default_sale_rate IS NULL OR default_sale_rate <= 0)
			 ORDER BY name LIMIT 5`),
		a.runDataQualityCheck(ctx, tenantID, "materials_no_unit",
			"Materials without a base unit", "Stock and consumption cannot be converted.", "warning",
			`SELECT count(*) FROM materials WHERE tenant_id=$1 AND status='active' AND base_unit_id IS NULL`,
			`SELECT id::text, name, code FROM materials
			 WHERE tenant_id=$1 AND status='active' AND base_unit_id IS NULL ORDER BY name LIMIT 5`),
		a.runDataQualityCheck(ctx, tenantID, "materials_zero_cost",
			"Materials with zero standard cost", "Stock valuation and WIP value will understate cost.", "info",
			`SELECT count(*) FROM materials WHERE tenant_id=$1 AND status='active' AND standard_cost=0`,
			`SELECT id::text, name, code FROM materials
			 WHERE tenant_id=$1 AND status='active' AND standard_cost=0 ORDER BY name LIMIT 5`),
		a.runDataQualityCheck(ctx, tenantID, "invoice_lines_no_hsn",
			"Invoice lines without HSN/SAC", "GSTR-1 HSN reporting will be incomplete.", "warning",
			`SELECT count(*) FROM sales_invoice_lines l
			   JOIN sales_invoices i ON i.tenant_id=l.tenant_id AND i.id=l.invoice_id
			 WHERE l.tenant_id=$1 AND i.status NOT IN ('draft','void')
			   AND (l.hsn_code IS NULL OR l.hsn_code='')`,
			`SELECT l.id::text, i.invoice_number, l.description FROM sales_invoice_lines l
			   JOIN sales_invoices i ON i.tenant_id=l.tenant_id AND i.id=l.invoice_id
			 WHERE l.tenant_id=$1 AND i.status NOT IN ('draft','void')
			   AND (l.hsn_code IS NULL OR l.hsn_code='') ORDER BY i.invoice_date DESC LIMIT 5`),
		a.runDataQualityCheck(ctx, tenantID, "routes_no_stages",
			"Production routes without stages", "Work orders cannot be released on these routes.", "warning",
			`SELECT count(*) FROM production_routes r WHERE r.tenant_id=$1
			   AND NOT EXISTS (SELECT 1 FROM production_route_stages s
			                   WHERE s.tenant_id=r.tenant_id AND s.route_id=r.id)`,
			`SELECT r.id::text, r.name, r.code FROM production_routes r WHERE r.tenant_id=$1
			   AND NOT EXISTS (SELECT 1 FROM production_route_stages s
			                   WHERE s.tenant_id=r.tenant_id AND s.route_id=r.id)
			 ORDER BY r.name LIMIT 5`),
		a.runDataQualityCheck(ctx, tenantID, "orders_no_address",
			"Open orders without a delivery address", "Dispatch needs a destination.", "info",
			`SELECT count(*) FROM sales_orders WHERE tenant_id=$1
			   AND status NOT IN ('cancelled','closed','delivered')
			   AND (delivery_address IS NULL OR delivery_address='')`,
			`SELECT id::text, order_number, customer_id::text FROM sales_orders WHERE tenant_id=$1
			   AND status NOT IN ('cancelled','closed','delivered')
			   AND (delivery_address IS NULL OR delivery_address='')
			 ORDER BY received_date DESC LIMIT 5`),
		a.runDataQualityCheck(ctx, tenantID, "suppliers_no_gstin",
			"Suppliers without GSTIN", "Input tax credit cannot be claimed.", "warning",
			`SELECT count(*) FROM suppliers WHERE tenant_id=$1 AND status='active'
			   AND (gstin IS NULL OR gstin='')`,
			`SELECT id::text, name, code FROM suppliers WHERE tenant_id=$1 AND status='active'
			   AND (gstin IS NULL OR gstin='') ORDER BY name LIMIT 5`),
	}
	totalIssues := 0
	for _, check := range checks {
		totalIssues += check.Count
	}
	writeData(w, http.StatusOK, map[string]any{
		"checks": checks, "total_issues": totalIssues,
	}, nil)
}
