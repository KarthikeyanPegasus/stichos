package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

var warehouseDatasets = map[string]string{
	"customers": `SELECT id::text, code, name, COALESCE(email::text,''), COALESCE(phone,''),
		COALESCE(gstin,''), status, updated_at FROM customers
		WHERE tenant_id=$1 AND updated_at > $2 ORDER BY updated_at LIMIT $3`,
	"orders": `SELECT id::text, order_number, customer_id::text, status, received_date::text,
		grand_total::text, updated_at FROM sales_orders
		WHERE tenant_id=$1 AND updated_at > $2 ORDER BY updated_at LIMIT $3`,
	"invoices": `SELECT id::text, invoice_number, customer_id::text, status, invoice_date::text,
		grand_total::text, amount_paid::text, currency, updated_at FROM sales_invoices
		WHERE tenant_id=$1 AND updated_at > $2 ORDER BY updated_at LIMIT $3`,
	"production_entries": `SELECT id::text, entry_number, work_order_id::text, production_date::text,
		good_quantity::text, reject_quantity::text, rework_quantity::text, created_at FROM production_entries
		WHERE tenant_id=$1 AND created_at > $2 ORDER BY created_at LIMIT $3`,
	"receipts": `SELECT id::text, receipt_number, customer_id::text, receipt_date::text,
		amount::text, method, created_at FROM customer_receipts
		WHERE tenant_id=$1 AND created_at > $2 ORDER BY created_at LIMIT $3`,
}

// handleWarehouseExport streams NDJSON for a dataset since a timestamp, which
// is the shape most warehouse/BI loaders expect.
func (a *API) handleWarehouseExport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "data.export") {
		return
	}
	dataset := strings.TrimSpace(r.PathValue("dataset"))
	query, ok := warehouseDatasets[dataset]
	if !ok {
		a.fail(w, r, invalid("dataset", "INVALID", "Unknown warehouse dataset."))
		return
	}
	since := time.Unix(0, 0)
	if raw := strings.TrimSpace(r.URL.Query().Get("since")); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			a.fail(w, r, invalid("since", "INVALID", "Since must be an RFC3339 timestamp."))
			return
		}
		since = parsed
	}
	limit, err := parseLimit(r.URL.Query().Get("limit"), 1000)
	if err != nil || limit > 10000 {
		a.fail(w, r, invalid("limit", "OUT_OF_RANGE", "Limit must be between 1 and 10000."))
		return
	}
	rows, err := a.queryMaps(r.Context(), query, p.ActiveTenant.ID, since, limit)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="warehouse-`+dataset+`.ndjson"`)
	encoder := json.NewEncoder(w)
	for _, row := range rows {
		if err := encoder.Encode(row); err != nil {
			return
		}
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
		Action: "data.exported", EntityType: "warehouse_export",
		After:         map[string]any{"dataset": dataset, "rows": len(rows), "since": since},
		CorrelationID: correlationID(r.Context()),
	})
}
