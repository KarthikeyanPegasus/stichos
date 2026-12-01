package httpapi

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// enforceEntitlement checks the current subscription's plan entitlement for a
// feature. A NULL limit means unlimited; disabled features are blocked.
func (a *API) enforceEntitlement(ctx context.Context, tenantID, feature string, projected int64) error {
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
	if limit != nil && projected > *limit && enforcement == "block" {
		return invalid(feature, "LIMIT_EXCEEDED", "The current plan limit for "+feature+" has been reached.")
	}
	return nil
}

func (a *API) checkSeatEntitlement(ctx context.Context, tenantID string) error {
	var seats int64
	if err := a.pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM tenant_memberships WHERE tenant_id=$1 AND status='active')
		     + (SELECT count(*) FROM invitations WHERE tenant_id=$1 AND status='pending'
		        AND expires_at > now())`, tenantID).Scan(&seats); err != nil {
		return err
	}
	return a.enforceEntitlement(ctx, tenantID, "users", seats+1)
}

func (a *API) checkLocationEntitlement(ctx context.Context, tenantID string) error {
	var locations int64
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM tenant_locations WHERE tenant_id=$1`, tenantID).Scan(&locations); err != nil {
		return err
	}
	return a.enforceEntitlement(ctx, tenantID, "locations", locations+1)
}
