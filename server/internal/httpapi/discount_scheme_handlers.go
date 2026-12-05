package httpapi

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListDiscountSchemes(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name, discount_type, discount_value::text, min_subtotal::text, active
		FROM discount_schemes WHERE tenant_id=$1 ORDER BY code`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name, discountType, value, minSubtotal string
		var active bool
		if err := rows.Scan(&id, &code, &name, &discountType, &value, &minSubtotal, &active); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "code": code, "name": name,
			"discount_type": discountType, "discount_value": value, "min_subtotal": minSubtotal,
			"active": active})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleSaveDiscountScheme(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.edit") {
		return
	}
	var req struct {
		Code          string `json:"code"`
		Name          string `json:"name"`
		DiscountType  string `json:"discount_type"`
		DiscountValue string `json:"discount_value"`
		MinSubtotal   string `json:"min_subtotal"`
		Active        bool   `json:"active"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	name := strings.TrimSpace(req.Name)
	if code == "" || len(code) > 40 || name == "" || len(name) > 120 {
		a.fail(w, r, invalid("code", "INVALID", "Scheme code and name are required."))
		return
	}
	if req.DiscountType != "percent" && req.DiscountType != "fixed" {
		a.fail(w, r, invalid("discount_type", "INVALID", "Discount type must be percent or fixed."))
		return
	}
	value, err := parseDecimal(req.DiscountValue, "discount_value", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	minSubtotal := decimal.Zero
	if strings.TrimSpace(req.MinSubtotal) != "" {
		minSubtotal, err = parseDecimal(req.MinSubtotal, "min_subtotal", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if req.DiscountType == "percent" && value.GreaterThan(decimal.NewFromInt(100)) {
		a.fail(w, r, invalid("discount_value", "OUT_OF_RANGE", "A percentage scheme cannot exceed 100%."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO discount_schemes (tenant_id, code, name, discount_type, discount_value, min_subtotal, active)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (tenant_id, code) DO UPDATE SET name=EXCLUDED.name,
		  discount_type=EXCLUDED.discount_type, discount_value=EXCLUDED.discount_value,
		  min_subtotal=EXCLUDED.min_subtotal, active=EXCLUDED.active, updated_at=now()
		RETURNING id`, tenantID, code, name, req.DiscountType, value.StringFixed(4),
		minSubtotal.StringFixed(4), req.Active).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "discount_scheme.saved", EntityType: "discount_scheme", EntityID: &id,
		After: map[string]any{"code": code, "type": req.DiscountType, "value": value.StringFixed(2),
			"min_subtotal": minSubtotal.StringFixed(2), "active": req.Active},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusCreated, map[string]string{"id": id, "code": code}, nil)
}

func (a *API) handleDeleteDiscountScheme(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM discount_schemes WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
