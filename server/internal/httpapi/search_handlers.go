package httpapi

import (
	"net/http"
	"strings"

	"github.com/sewio/sewio/internal/identity"
)

type searchHit struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	Label    string `json:"label"`
	Sublabel string `json:"sublabel"`
	Meta     string `json:"meta,omitempty"`
}

// handleGlobalSearch searches the records a user is allowed to view. It is a
// navigation aid, not an export: every group is capped and tenant-scoped.
func (a *API) handleGlobalSearch(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	term := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(term) < 2 || len(term) > 80 {
		writeData(w, http.StatusOK, []searchHit{}, nil)
		return
	}
	pattern := "%" + term + "%"
	sections := []struct {
		permission string
		sql        string
	}{
		{"customers.view", `SELECT 'customer', id::text, name, code, '' FROM customers
			WHERE tenant_id = $1 AND (name ILIKE $2 OR code ILIKE $2 OR COALESCE(phone,'') ILIKE $2) ORDER BY name LIMIT 5`},
		{"orders.view", `SELECT 'order', o.id::text, o.order_number, c.name, o.status FROM sales_orders o
			JOIN customers c ON c.tenant_id = o.tenant_id AND c.id = o.customer_id
			WHERE o.tenant_id = $1 AND (o.order_number ILIKE $2 OR c.name ILIKE $2) ORDER BY o.created_at DESC LIMIT 5`},
		{"billing.view", `SELECT 'invoice', id::text, invoice_number, customer_name, status FROM sales_invoices
			WHERE tenant_id = $1 AND (invoice_number ILIKE $2 OR customer_name ILIKE $2) ORDER BY invoice_date DESC LIMIT 5`},
		{"products.view", `SELECT 'product', id::text, name, sku, status FROM products
			WHERE tenant_id = $1 AND (name ILIKE $2 OR sku ILIKE $2) ORDER BY name LIMIT 5`},
		{"materials.view", `SELECT 'material', id::text, name, code, '' FROM materials
			WHERE tenant_id = $1 AND (name ILIKE $2 OR code ILIKE $2) ORDER BY name LIMIT 5`},
		{"suppliers.view", `SELECT 'supplier', id::text, name, COALESCE(code,''), '' FROM suppliers
			WHERE tenant_id = $1 AND (name ILIKE $2 OR COALESCE(code,'') ILIKE $2) ORDER BY name LIMIT 5`},
	}
	hits := []searchHit{}
	for _, section := range sections {
		if !p.Can(section.permission) {
			continue
		}
		rows, err := a.pool.Query(r.Context(), section.sql, p.ActiveTenant.ID, pattern)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		for rows.Next() {
			var hit searchHit
			if err := rows.Scan(&hit.Type, &hit.ID, &hit.Label, &hit.Sublabel, &hit.Meta); err != nil {
				rows.Close()
				a.fail(w, r, err)
				return
			}
			hits = append(hits, hit)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	writeData(w, http.StatusOK, hits, nil)
}
