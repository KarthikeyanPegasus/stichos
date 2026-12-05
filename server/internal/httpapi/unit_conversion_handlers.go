package httpapi

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListUnitConversions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "materials.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT c.id, c.from_unit_id, f.code, f.name, c.to_unit_id, t.code, t.name, c.factor::text
		FROM unit_conversions c
		JOIN units_of_measure f ON f.tenant_id=c.tenant_id AND f.id=c.from_unit_id
		JOIN units_of_measure t ON t.tenant_id=c.tenant_id AND t.id=c.to_unit_id
		WHERE c.tenant_id=$1 ORDER BY f.code, t.code`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, fromID, fromCode, fromName, toID, toCode, toName, factor string
		if err := rows.Scan(&id, &fromID, &fromCode, &fromName, &toID, &toCode, &toName, &factor); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "from_unit_id": fromID,
			"from_code": fromCode, "from_name": fromName, "to_unit_id": toID,
			"to_code": toCode, "to_name": toName, "factor": factor})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleSaveUnitConversion(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "materials.edit") {
		return
	}
	var req struct {
		FromUnitID string `json:"from_unit_id"`
		ToUnitID   string `json:"to_unit_id"`
		Factor     string `json:"factor"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.FromUnitID); err != nil {
		a.fail(w, r, invalid("from_unit_id", "INVALID", "Select a valid from unit."))
		return
	}
	if _, err := uuid.Parse(req.ToUnitID); err != nil {
		a.fail(w, r, invalid("to_unit_id", "INVALID", "Select a valid to unit."))
		return
	}
	if req.FromUnitID == req.ToUnitID {
		a.fail(w, r, invalid("to_unit_id", "INVALID", "From and to units must differ."))
		return
	}
	factor, err := parseDecimal(req.Factor, "factor", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var count int
	if err := a.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM units_of_measure WHERE tenant_id=$1 AND id=ANY($2::uuid[])`,
		tenantID, []string{req.FromUnitID, req.ToUnitID}).Scan(&count); err != nil || count != 2 {
		a.fail(w, r, invalid("units", "NOT_FOUND", "Both units must exist in the workspace."))
		return
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO unit_conversions (tenant_id, from_unit_id, to_unit_id, factor)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (tenant_id, from_unit_id, to_unit_id) DO UPDATE SET factor=EXCLUDED.factor
		RETURNING id`, tenantID, req.FromUnitID, req.ToUnitID, factor.String()).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "inventory.unit_conversion_saved", EntityType: "unit_conversion", EntityID: &id,
		After:         map[string]any{"from": req.FromUnitID, "to": req.ToUnitID, "factor": factor.String()},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleDeleteUnitConversion(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "materials.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM unit_conversions WHERE tenant_id=$1 AND id=$2`,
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

func (a *API) handleConvertUnit(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "materials.view") {
		return
	}
	fromID := strings.TrimSpace(r.URL.Query().Get("from"))
	toID := strings.TrimSpace(r.URL.Query().Get("to"))
	quantityRaw := strings.TrimSpace(r.URL.Query().Get("quantity"))
	if _, err := uuid.Parse(fromID); err != nil {
		a.fail(w, r, invalid("from", "INVALID", "Select a valid from unit."))
		return
	}
	if _, err := uuid.Parse(toID); err != nil {
		a.fail(w, r, invalid("to", "INVALID", "Select a valid to unit."))
		return
	}
	quantity := decimal.NewFromInt(1)
	if quantityRaw != "" {
		parsed, err := parseDecimal(quantityRaw, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		quantity = parsed
	}
	tenantID := p.ActiveTenant.ID
	if fromID == toID {
		writeData(w, http.StatusOK, map[string]any{"from_unit_id": fromID, "to_unit_id": toID,
			"quantity": quantity.StringFixed(4), "converted": quantity.StringFixed(4), "factor": "1"}, nil)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT from_unit_id::text, to_unit_id::text, factor::text
		FROM unit_conversions WHERE tenant_id=$1`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	graph := map[string][]unitEdge{}
	for rows.Next() {
		var from, to, factor string
		if err := rows.Scan(&from, &to, &factor); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		value := decimal.RequireFromString(factor)
		graph[from] = append(graph[from], unitEdge{to: to, factor: value})
		graph[to] = append(graph[to], unitEdge{to: from, factor: decimal.NewFromInt(1).Div(value)})
	}
	rows.Close()
	factor, ok := findConversion(graph, fromID, toID)
	if !ok {
		a.fail(w, r, invalid("conversion", "CONVERSION_REQUIRED", "No conversion path exists between these units."))
		return
	}
	converted := quantity.Mul(factor)
	writeData(w, http.StatusOK, map[string]any{"from_unit_id": fromID, "to_unit_id": toID,
		"quantity": quantity.StringFixed(4), "factor": factor.StringFixed(10),
		"converted": converted.StringFixed(4)}, nil)
}

type unitEdge struct {
	to     string
	factor decimal.Decimal
}

func findConversion(graph map[string][]unitEdge, from, to string) (decimal.Decimal, bool) {
	return findConversionRec(graph, from, to, map[string]bool{from: true})
}

func findConversionRec(graph map[string][]unitEdge, current, target string, seen map[string]bool) (decimal.Decimal, bool) {
	for _, edge := range graph[current] {
		if edge.to == target {
			return edge.factor, true
		}
		if seen[edge.to] {
			continue
		}
		seen[edge.to] = true
		if rest, ok := findConversionRec(graph, edge.to, target, seen); ok {
			return edge.factor.Mul(rest), true
		}
	}
	return decimal.Zero, false
}
