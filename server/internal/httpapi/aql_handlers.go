package httpapi

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListAQLPlans(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, inspection_level, aql::text, lot_min, lot_max, sample_size,
		       accept_number, reject_number
		FROM aql_plans ORDER BY aql, lot_min`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, level, aql string
		var lotMin, lotMax, sample, accept, reject int
		if err := rows.Scan(&id, &code, &level, &aql, &lotMin, &lotMax, &sample, &accept, &reject); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "code": code, "inspection_level": level,
			"aql": aql, "lot_min": lotMin, "lot_max": lotMax, "sample_size": sample,
			"accept_number": accept, "reject_number": reject})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleResolveAQLPlan(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.view") {
		return
	}
	lotSizeRaw := strings.TrimSpace(r.URL.Query().Get("lot_size"))
	if lotSizeRaw == "" {
		a.fail(w, r, invalid("lot_size", "REQUIRED", "Provide the lot size."))
		return
	}
	lotSize, err := parseDecimal(lotSizeRaw, "lot_size", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	aql := "2.5"
	if raw := strings.TrimSpace(r.URL.Query().Get("aql")); raw != "" {
		if _, err := decimal.NewFromString(raw); err != nil {
			a.fail(w, r, invalid("aql", "INVALID", "AQL must be numeric."))
			return
		}
		aql = raw
	}
	var id, code, level, aqlValue string
	var lotMin, lotMax, sample, accept, reject int
	err = a.pool.QueryRow(r.Context(), `
		SELECT id, code, inspection_level, aql::text, lot_min, lot_max, sample_size,
		       accept_number, reject_number
		FROM aql_plans
		WHERE aql=$1 AND $2::numeric >= lot_min AND $2::numeric <= lot_max
		ORDER BY inspection_level, lot_min LIMIT 1`, aql, lotSize.String()).Scan(&id, &code, &level,
		&aqlValue, &lotMin, &lotMax, &sample, &accept, &reject)
	if err != nil {
		a.fail(w, r, invalid("lot_size", "NOT_FOUND", "No sampling plan covers this lot size and AQL."))
		return
	}
	writeData(w, http.StatusOK, map[string]any{"id": id, "code": code, "inspection_level": level,
		"aql": aqlValue, "lot_size": lotSize.StringFixed(0), "lot_min": lotMin, "lot_max": lotMax,
		"sample_size": sample, "accept_number": accept, "reject_number": reject,
		"accept_if_defects_at_or_below": accept, "reject_if_defects_at_or_above": reject}, nil)
}

func (a *API) handleCreateInspectionMeasurements(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.create") {
		return
	}
	inspectionID := r.PathValue("id")
	if _, err := uuid.Parse(inspectionID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Characteristic string   `json:"characteristic"`
		Unit           string   `json:"unit"`
		LowerLimit     string   `json:"lower_limit"`
		UpperLimit     string   `json:"upper_limit"`
		Values         []string `json:"values"`
		Notes          string   `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Characteristic = strings.TrimSpace(req.Characteristic)
	if req.Characteristic == "" || len(req.Characteristic) > 160 {
		a.fail(w, r, invalid("characteristic", "REQUIRED", "Characteristic is required."))
		return
	}
	if len(req.Values) == 0 || len(req.Values) > 500 {
		a.fail(w, r, invalid("values", "OUT_OF_RANGE", "Provide between 1 and 500 measurements."))
		return
	}
	var lower, upper *decimal.Decimal
	if strings.TrimSpace(req.LowerLimit) != "" {
		parsed, err := decimal.NewFromString(req.LowerLimit)
		if err != nil {
			a.fail(w, r, invalid("lower_limit", "INVALID", "Lower limit must be numeric."))
			return
		}
		lower = &parsed
	}
	if strings.TrimSpace(req.UpperLimit) != "" {
		parsed, err := decimal.NewFromString(req.UpperLimit)
		if err != nil {
			a.fail(w, r, invalid("upper_limit", "INVALID", "Upper limit must be numeric."))
			return
		}
		upper = &parsed
	}
	if lower != nil && upper != nil && lower.GreaterThan(*upper) {
		a.fail(w, r, invalid("lower_limit", "OUT_OF_RANGE", "Lower limit must not exceed the upper limit."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM qc_inspections WHERE tenant_id=$1 AND id=$2)`,
		tenantID, inspectionID).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}
	passedCount, failedCount := 0, 0
	for index, raw := range req.Values {
		value, err := decimal.NewFromString(strings.TrimSpace(raw))
		if err != nil {
			a.fail(w, r, invalid("values", "INVALID", "Measurement "+(strings.TrimSpace(raw))+" is not numeric."))
			return
		}
		passed := true
		if lower != nil && value.LessThan(*lower) {
			passed = false
		}
		if upper != nil && value.GreaterThan(*upper) {
			passed = false
		}
		if passed {
			passedCount++
		} else {
			failedCount++
		}
		var lowerArg, upperArg any
		if lower != nil {
			lowerArg = lower.StringFixed(6)
		}
		if upper != nil {
			upperArg = upper.StringFixed(6)
		}
		if _, err := a.pool.Exec(r.Context(), `
			INSERT INTO qc_inspection_measurements (tenant_id, inspection_id, characteristic, unit,
			  sample_number, measured_value, lower_limit, upper_limit, passed, notes)
			VALUES ($1,$2,$3,NULLIF($4,''),$5,$6,$7,$8,$9,NULLIF($10,''))`,
			tenantID, inspectionID, req.Characteristic, req.Unit, index+1, value.StringFixed(6),
			lowerArg, upperArg, passed, nullIfEmpty(req.Notes)); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "quality.measurements_recorded", EntityType: "qc_inspection", EntityID: &inspectionID,
		After: map[string]any{"characteristic": req.Characteristic, "samples": len(req.Values),
			"passed": passedCount, "failed": failedCount},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusCreated, map[string]any{"characteristic": req.Characteristic,
		"samples": len(req.Values), "passed": passedCount, "failed": failedCount}, nil)
}

func (a *API) handleListInspectionMeasurements(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.view") {
		return
	}
	inspectionID := r.PathValue("id")
	if _, err := uuid.Parse(inspectionID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, characteristic, COALESCE(unit,''), sample_number, measured_value::text,
		       COALESCE(lower_limit::text,''), COALESCE(upper_limit::text,''), passed, COALESCE(notes,'')
		FROM qc_inspection_measurements
		WHERE tenant_id=$1 AND inspection_id=$2 ORDER BY characteristic, sample_number`,
		p.ActiveTenant.ID, inspectionID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, characteristic, unit, value, lower, upper, notes string
		var sample int
		var passed bool
		if err := rows.Scan(&id, &characteristic, &unit, &sample, &value, &lower, &upper, &passed, &notes); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "characteristic": characteristic, "unit": unit,
			"sample_number": sample, "measured_value": value, "lower_limit": lower,
			"upper_limit": upper, "passed": passed, "notes": notes})
	}
	writeData(w, http.StatusOK, out, nil)
}
