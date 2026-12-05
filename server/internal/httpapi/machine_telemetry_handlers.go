package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

type machineTelemetryOverviewRow struct {
	MachineID        string     `json:"machine_id"`
	MachineCode      string     `json:"machine_code"`
	Name             string     `json:"name"`
	MachineStatus    string     `json:"machine_status"`
	TelemetryState   string     `json:"telemetry_state"`
	LastValue        *string    `json:"last_value,omitempty"`
	LastUnit         *string    `json:"last_unit,omitempty"`
	LastReadingAt    *time.Time `json:"last_reading_at,omitempty"`
	Readings24h      int        `json:"readings_24h"`
	Avg24h           *string    `json:"avg_24h,omitempty"`
	Min24h           *string    `json:"min_24h,omitempty"`
	Max24h           *string    `json:"max_24h,omitempty"`
	IdleAfterMinutes int        `json:"idle_after_minutes"`
}

type machineTelemetryReading struct {
	ID         string    `json:"id"`
	Value      *string   `json:"value,omitempty"`
	Unit       *string   `json:"unit,omitempty"`
	Status     *string   `json:"status,omitempty"`
	RecordedAt time.Time `json:"recorded_at"`
}

type machineTelemetryDaily struct {
	Day               string  `json:"day"`
	Readings          int     `json:"readings"`
	RunningReadings   int     `json:"running_readings"`
	IdleReadings      int     `json:"idle_readings"`
	BreakdownReadings int     `json:"breakdown_readings"`
	AvgValue          *string `json:"avg_value,omitempty"`
	MinValue          *string `json:"min_value,omitempty"`
	MaxValue          *string `json:"max_value,omitempty"`
	LastValue         *string `json:"last_value,omitempty"`
	LastUnit          *string `json:"last_unit,omitempty"`
}

type machineTelemetryRule struct {
	MachineID        string  `json:"machine_id"`
	MinValue         *string `json:"min_value,omitempty"`
	MaxValue         *string `json:"max_value,omitempty"`
	IdleAfterMinutes int     `json:"idle_after_minutes"`
	Enabled          bool    `json:"enabled"`
}

func (a *API) handleMachineTelemetryOverview(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "machines.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT m.id, m.machine_code, m.name, m.status,
		       lr.value::text, lr.unit, lr.recorded_at,
		       COALESCE(r24.cnt,0), r24.avg_value::text, r24.min_value::text, r24.max_value::text,
		       COALESCE(mtr.idle_after_minutes,30), COALESCE(lr.status,'')
		FROM machines m
		LEFT JOIN LATERAL (
		  SELECT value, unit, recorded_at, status FROM hardware_readings hr
		  WHERE hr.tenant_id=m.tenant_id AND hr.machine_id=m.id
		  ORDER BY hr.recorded_at DESC LIMIT 1
		) lr ON TRUE
		LEFT JOIN LATERAL (
		  SELECT count(*) cnt, avg(value) avg_value, min(value) min_value, max(value) max_value
		  FROM hardware_readings hr
		  WHERE hr.tenant_id=m.tenant_id AND hr.machine_id=m.id
		    AND hr.recorded_at >= now()-interval '24 hours'
		) r24 ON TRUE
		LEFT JOIN machine_telemetry_rules mtr ON mtr.tenant_id=m.tenant_id AND mtr.machine_id=m.id
		WHERE m.tenant_id=$1 ORDER BY m.name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []machineTelemetryOverviewRow{}
	now := time.Now()
	for rows.Next() {
		var item machineTelemetryOverviewRow
		var latestStatus string
		if err := rows.Scan(&item.MachineID, &item.MachineCode, &item.Name, &item.MachineStatus,
			&item.LastValue, &item.LastUnit, &item.LastReadingAt, &item.Readings24h,
			&item.Avg24h, &item.Min24h, &item.Max24h, &item.IdleAfterMinutes, &latestStatus); err != nil {
			a.fail(w, r, err)
			return
		}
		item.TelemetryState = telemetryState(item.LastReadingAt, latestStatus, item.IdleAfterMinutes, now)
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func telemetryState(last *time.Time, status string, idleAfter int, now time.Time) string {
	if last == nil {
		return "no_data"
	}
	if now.Sub(*last) > time.Duration(idleAfter)*time.Minute {
		return "offline"
	}
	switch status {
	case "breakdown":
		return "breakdown"
	case "maintenance":
		return "maintenance"
	case "idle":
		return "idle"
	}
	return "running"
}

func (a *API) handleMachineTelemetry(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "machines.view") {
		return
	}
	machineID := r.PathValue("id")
	if _, err := uuid.Parse(machineID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var code, name, status string
	if err := a.pool.QueryRow(r.Context(), `SELECT machine_code, name, status FROM machines WHERE tenant_id=$1 AND id=$2`,
		tenantID, machineID).Scan(&code, &name, &status); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	from := time.Now().AddDate(0, 0, -14).Format("2006-01-02")
	to := time.Now().Format("2006-01-02")
	if value := strings.TrimSpace(r.URL.Query().Get("from")); value != "" {
		if _, err := time.Parse("2006-01-02", value); err != nil {
			a.fail(w, r, invalid("from", "INVALID", "From date must be YYYY-MM-DD."))
			return
		}
		from = value
	}
	if value := strings.TrimSpace(r.URL.Query().Get("to")); value != "" {
		if _, err := time.Parse("2006-01-02", value); err != nil {
			a.fail(w, r, invalid("to", "INVALID", "To date must be YYYY-MM-DD."))
			return
		}
		to = value
	}
	readings := []machineTelemetryReading{}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, value::text, unit, status, recorded_at FROM hardware_readings
		WHERE tenant_id=$1 AND machine_id=$2 ORDER BY recorded_at DESC LIMIT 200`, tenantID, machineID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for rows.Next() {
		var item machineTelemetryReading
		if err := rows.Scan(&item.ID, &item.Value, &item.Unit, &item.Status, &item.RecordedAt); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		readings = append(readings, item)
	}
	rows.Close()
	daily := []machineTelemetryDaily{}
	rows, err = a.pool.Query(r.Context(), `
		SELECT day::text, readings, running_readings, idle_readings, breakdown_readings,
		       avg_value::text, min_value::text, max_value::text, last_value::text, last_unit
		FROM machine_telemetry_daily
		WHERE tenant_id=$1 AND machine_id=$2 AND day BETWEEN $3 AND $4 ORDER BY day`, tenantID, machineID, from, to)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for rows.Next() {
		var item machineTelemetryDaily
		if err := rows.Scan(&item.Day, &item.Readings, &item.RunningReadings, &item.IdleReadings,
			&item.BreakdownReadings, &item.AvgValue, &item.MinValue, &item.MaxValue,
			&item.LastValue, &item.LastUnit); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		daily = append(daily, item)
	}
	rows.Close()
	var rule machineTelemetryRule
	rule.MachineID = machineID
	rule.IdleAfterMinutes = 30
	rule.Enabled = false
	err = a.pool.QueryRow(r.Context(), `
		SELECT min_value::text, max_value::text, idle_after_minutes, enabled
		FROM machine_telemetry_rules WHERE tenant_id=$1 AND machine_id=$2`, tenantID, machineID).
		Scan(&rule.MinValue, &rule.MaxValue, &rule.IdleAfterMinutes, &rule.Enabled)
	if err != nil && err != pgx.ErrNoRows {
		a.fail(w, r, err)
		return
	}
	var summary struct {
		Readings int64  `json:"readings"`
		Avg      string `json:"avg"`
		Min      string `json:"min"`
		Max      string `json:"max"`
	}
	_ = a.pool.QueryRow(r.Context(), `
		SELECT count(*), COALESCE(avg(value),0)::text, COALESCE(min(value),0)::text, COALESCE(max(value),0)::text
		FROM hardware_readings WHERE tenant_id=$1 AND machine_id=$2`, tenantID, machineID).
		Scan(&summary.Readings, &summary.Avg, &summary.Min, &summary.Max)
	writeData(w, http.StatusOK, map[string]any{
		"machine": map[string]string{"id": machineID, "code": code, "name": name, "status": status},
		"rule":    rule, "summary": summary, "readings": readings, "daily": daily,
		"range": map[string]string{"from": from, "to": to},
	}, nil)
}

func (a *API) handleSaveMachineTelemetryRule(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "machines.edit") {
		return
	}
	machineID := r.PathValue("id")
	if _, err := uuid.Parse(machineID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		MinValue         string `json:"min_value"`
		MaxValue         string `json:"max_value"`
		IdleAfterMinutes int    `json:"idle_after_minutes"`
		Enabled          bool   `json:"enabled"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.IdleAfterMinutes <= 0 || req.IdleAfterMinutes > 1440 {
		req.IdleAfterMinutes = 30
	}
	var minValue, maxValue *string
	if strings.TrimSpace(req.MinValue) != "" {
		value, err := parseDecimal(req.MinValue, "min_value", decimal.NewFromInt(-1_000_000_000), decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		text := value.StringFixed(6)
		minValue = &text
	}
	if strings.TrimSpace(req.MaxValue) != "" {
		value, err := parseDecimal(req.MaxValue, "max_value", decimal.NewFromInt(-1_000_000_000), decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		text := value.StringFixed(6)
		maxValue = &text
	}
	if minValue != nil && maxValue != nil && decimal.RequireFromString(*minValue).GreaterThan(decimal.RequireFromString(*maxValue)) {
		a.fail(w, r, invalid("min_value", "INVALID", "Minimum value cannot exceed the maximum."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM machines WHERE tenant_id=$1 AND id=$2)`,
		tenantID, machineID).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO machine_telemetry_rules (tenant_id, machine_id, min_value, max_value, idle_after_minutes, enabled)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (tenant_id, machine_id) DO UPDATE SET min_value=EXCLUDED.min_value,
		  max_value=EXCLUDED.max_value, idle_after_minutes=EXCLUDED.idle_after_minutes,
		  enabled=EXCLUDED.enabled, updated_at=now()`,
		tenantID, machineID, minValue, maxValue, req.IdleAfterMinutes, req.Enabled); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "machine.telemetry_rule_saved", EntityType: "machine", EntityID: &machineID,
		After: map[string]any{"min_value": req.MinValue, "max_value": req.MaxValue,
			"idle_after_minutes": req.IdleAfterMinutes, "enabled": req.Enabled},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusOK, map[string]string{"status": "saved"}, nil)
}
