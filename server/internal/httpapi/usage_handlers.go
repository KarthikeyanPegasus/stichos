package httpapi

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/metering"
)

type usageMetric struct {
	Key         string  `json:"key"`
	Label       string  `json:"label"`
	Used        int64   `json:"used"`
	Unit        string  `json:"unit"`
	Limit       *int64  `json:"limit,omitempty"`
	Enforcement string  `json:"enforcement"`
	Percent     float64 `json:"percent"`
}

func (a *API) handleGetUsage(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	tenantID := p.ActiveTenant.ID
	usage, err := metering.Compute(r.Context(), a.pool, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	limits := map[string]struct {
		limit       *int64
		enforcement string
	}{}
	rows, err := a.pool.Query(r.Context(), `
		SELECT pe.feature_key, pe.limit_value, pe.enforcement
		FROM subscriptions s
		JOIN plan_entitlements pe ON pe.plan_id=s.plan_id
		WHERE s.tenant_id=$1
		  AND pe.feature_key IN ('records','orders_monthly','messages_monthly','storage_gb','users','locations')
		ORDER BY s.created_at DESC`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var key, enforcement string
		var limit *int64
		if err := rows.Scan(&key, &limit, &enforcement); err != nil {
			a.fail(w, r, err)
			return
		}
		limits[key] = struct {
			limit       *int64
			enforcement string
		}{limit: limit, enforcement: enforcement}
	}
	var users, locations int64
	if err := a.pool.QueryRow(r.Context(), `
		SELECT (SELECT count(*) FROM tenant_memberships WHERE tenant_id=$1 AND status='active'),
		       (SELECT count(*) FROM tenant_locations WHERE tenant_id=$1)`, tenantID).Scan(&users, &locations); err != nil {
		a.fail(w, r, err)
		return
	}
	makeMetric := func(key, label, unit string, used int64) usageMetric {
		item := usageMetric{Key: key, Label: label, Used: used, Unit: unit}
		if limit, ok := limits[key]; ok {
			item.Limit = limit.limit
			item.Enforcement = limit.enforcement
			if limit.limit != nil {
				if *limit.limit > 0 {
					item.Percent = float64(used) / float64(*limit.limit) * 100
				} else if used > 0 {
					item.Percent = 100
				}
			}
		}
		return item
	}
	storageGB := decimal.NewFromInt(usage.StorageBytes).Div(decimal.NewFromInt(1024 * 1024 * 1024)).Round(2)
	metrics := []usageMetric{
		makeMetric(metering.Records, "Stored records", "records", usage.Records),
		makeMetric(metering.OrdersMonthly, "Orders this month", "orders", usage.OrdersMonthly),
		makeMetric(metering.MessagesMonthly, "Messages this month", "messages", usage.MessagesMonthly),
	}
	storage := makeMetric("storage_gb", "Attachment storage", "GB", int64(storageGB.IntPart()))
	storage.Used = usage.StorageBytes
	storage.Unit = "bytes"
	if limit, ok := limits["storage_gb"]; ok && limit.limit != nil {
		if *limit.limit > 0 {
			storage.Percent = float64(usage.StorageBytes) / float64(*limit.limit*1024*1024*1024) * 100
		} else if usage.StorageBytes > 0 {
			storage.Percent = 100
		}
	}
	metrics = append(metrics,
		storage,
		makeMetric("users", "Active users", "users", users),
		makeMetric("locations", "Locations", "locations", locations),
	)
	writeData(w, http.StatusOK, map[string]any{
		"storage_gb": storageGB.StringFixed(2),
		"metrics":    metrics,
	}, nil)
}

func (a *API) checkUsageEntitlement(ctx context.Context, tenantID, metric string, increment int64) error {
	feature := metric
	var limit *int64
	var enabled bool
	var enforcement string
	err := a.pool.QueryRow(ctx, `
		SELECT pe.limit_value, pe.enabled, pe.enforcement
		FROM subscriptions s
		JOIN plan_entitlements pe ON pe.plan_id=s.plan_id
		WHERE s.tenant_id=$1 AND pe.feature_key=$2
		ORDER BY s.created_at DESC LIMIT 1`, tenantID, feature).Scan(&limit, &enabled, &enforcement)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if !enabled {
		return invalid(feature, "FEATURE_DISABLED", "This feature is not enabled on the current plan.")
	}
	if limit == nil {
		return nil
	}
	usage, err := metering.Compute(ctx, a.pool, tenantID)
	if err != nil {
		return err
	}
	var used, cap int64
	switch metric {
	case metering.Records:
		used, cap = usage.Records, *limit
	case metering.OrdersMonthly:
		used, cap = usage.OrdersMonthly, *limit
	case metering.MessagesMonthly:
		used, cap = usage.MessagesMonthly, *limit
	case "storage_gb":
		used, cap = usage.StorageBytes, *limit*1024*1024*1024
	default:
		return nil
	}
	if enforcement == "block" && used+increment > cap {
		return invalid(feature, "LIMIT_EXCEEDED", "The current plan limit for "+feature+" has been reached.")
	}
	return nil
}
