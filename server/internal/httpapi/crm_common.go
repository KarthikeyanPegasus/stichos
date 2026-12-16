package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

type crmQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func requirePlatformAdmin(w http.ResponseWriter, r *http.Request, p identity.Principal) bool {
	if !p.PlatformAdmin {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "Platform administrator access is required.")
		return false
	}
	return true
}

func crmAudit(ctx context.Context, q audit.Execer, p identity.Principal, action, entityType, entityID string, before, after any, reason string) error {
	var idPtr *string
	if entityID != "" {
		idPtr = &entityID
	}
	return audit.Record(ctx, q, audit.Entry{
		ActorUserID: &p.User.ID, Action: action, EntityType: entityType, EntityID: idPtr,
		Before: before, After: after, Reason: reason, CorrelationID: correlationID(ctx),
	})
}

// queryMaps executes a SELECT and returns rows as JSON-friendly maps. Queries
// passed here must cast UUIDs to text and numerics appropriately.
func queryMaps(ctx context.Context, q crmQuerier, sql string, args ...any) ([]map[string]any, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	fields := rows.FieldDescriptions()
	out := []map[string]any{}
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return nil, err
		}
		row := make(map[string]any, len(fields))
		for i, f := range fields {
			v := values[i]
			if b, ok := v.([]byte); ok {
				if json.Valid(b) {
					var parsed any
					if json.Unmarshal(b, &parsed) == nil {
						v = parsed
					} else {
						v = string(b)
					}
				} else {
					v = string(b)
				}
			}
			row[f.Name] = v
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func queryOneMap(ctx context.Context, q crmQuerier, sql string, args ...any) (map[string]any, error) {
	rows, err := queryMaps(ctx, q, sql, args...)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errNotFound
	}
	return rows[0], nil
}

func jsonMap(raw []byte) map[string]any {
	out := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

func loadCRMSettings(ctx context.Context, q crmQuerier) (map[string]any, error) {
	rows, err := q.Query(ctx, `SELECT key, value FROM crm_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	settings := map[string]any{}
	for rows.Next() {
		var key string
		var raw []byte
		if err := rows.Scan(&key, &raw); err != nil {
			return nil, err
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		settings[key] = value
	}
	return settings, rows.Err()
}

func settingInt(settings map[string]any, key string, fallback int) int {
	if v, ok := settings[key]; ok {
		switch t := v.(type) {
		case float64:
			return int(t)
		case int:
			return t
		}
	}
	return fallback
}

func settingString(settings map[string]any, key, fallback string) string {
	if v, ok := settings[key].(string); ok && strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

func stageExists(ctx context.Context, q crmQuerier, code string) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM crm_pipeline_stages WHERE code=$1 AND active)`, code).Scan(&exists)
	return exists, err
}

// recalculateLeadScore recomputes the automatic score for a lead unless the
// lead has a manual score assigned. Returns the effective score.
func recalculateLeadScore(ctx context.Context, q crmQuerier, leadID string) (int, error) {
	var category string
	var discoveryRaw, verifiedRaw []byte
	var scoreSource string
	err := q.QueryRow(ctx, `
		SELECT COALESCE(c.business_category,''), l.discovery, l.discovery_verified, l.score_source
		FROM crm_leads l JOIN crm_companies c ON c.id=l.company_id WHERE l.id=$1`, leadID).
		Scan(&category, &discoveryRaw, &verifiedRaw, &scoreSource)
	if err != nil {
		return 0, err
	}
	if scoreSource == "manual" {
		var manual *int
		if err := q.QueryRow(ctx, `SELECT manual_score FROM crm_leads WHERE id=$1`, leadID).Scan(&manual); err != nil {
			return 0, err
		}
		if manual != nil {
			return *manual, nil
		}
	}
	weights := map[string]int{}
	enabled := map[string]bool{}
	rows, err := q.Query(ctx, `SELECT factor_key, weight, enabled FROM crm_scoring_weights WHERE score_type='fit'`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var key string
		var weight int
		var en bool
		if err := rows.Scan(&key, &weight, &en); err != nil {
			rows.Close()
			return 0, err
		}
		weights[key] = weight
		enabled[key] = en
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	factors := crm.ComputeFactors(category, jsonMap(discoveryRaw), jsonMap(verifiedRaw))
	score := crm.Score(weights, enabled, factors)
	if _, err := q.Exec(ctx, `UPDATE crm_leads SET current_lead_score=$2 WHERE id=$1`, leadID, score); err != nil {
		return 0, err
	}
	return score, nil
}

func nextLeadNumber(ctx context.Context, q crmQuerier) (string, error) {
	var n int64
	if err := q.QueryRow(ctx, `SELECT nextval('crm_lead_number_seq')`).Scan(&n); err != nil {
		return "", err
	}
	return fmt.Sprintf("CRM-%06d", n), nil
}

func parseDateParam(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return &t, nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return &t, nil
	}
	return nil, fmt.Errorf("invalid date %q", raw)
}

func parseFloatDefault(raw string, fallback float64) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return fallback
	}
	return v
}

// ---------------------------------------------------------------------------
// Settings, pipeline stages and scoring weights
// ---------------------------------------------------------------------------

func (a *API) handleCRMGetSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	settings, err := loadCRMSettings(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	notes := []string{
		"timezone", "quiet_hours_start", "quiet_hours_end", "daily_send_limit",
		"reminder_hours_before", "default_sequence", "discovery_fields", "sewio_website",
	}
	safe := map[string]any{}
	for _, key := range notes {
		if v, ok := settings[key]; ok {
			safe[key] = v
		}
	}
	stages, err := queryMaps(r.Context(), a.pool, `
		SELECT code, name, sort_order, color, is_terminal, is_default, active
		FROM crm_pipeline_stages ORDER BY sort_order, name`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	weights, err := queryMaps(r.Context(), a.pool, `
		SELECT factor_key, label, description, weight, enabled, score_type FROM crm_scoring_weights
		WHERE score_type='fit' ORDER BY weight DESC, factor_key`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	engagementWeights, err := queryMaps(r.Context(), a.pool, `
		SELECT factor_key, label, description, weight, enabled, score_type FROM crm_scoring_weights
		WHERE score_type='engagement' ORDER BY weight DESC, factor_key`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"engagement_weights": engagementWeights,
		"settings":           safe, "pipeline_stages": stages, "scoring_weights": weights,
		"template_variables": crm.TemplateVariablesFromListing(),
		"offer_statuses":     []string{"draft", "sent", "viewed", "negotiation", "accepted", "rejected", "expired"},
		"feature_statuses":   []string{"requested", "under_evaluation", "planned", "in_development", "available", "rejected"},
		"meeting_outcomes":   []string{"interested", "needs_more_information", "trial_requested", "offer_requested", "not_interested", "reschedule"},
		"follow_up_types":    []string{"email", "phone_call", "whatsapp", "product_demo", "in_person_meeting", "internal_research", "commercial_discussion"},
	}, nil)
}

func (a *API) handleCRMUpdateSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var req map[string]json.RawMessage
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	allowed := map[string]bool{
		"timezone": true, "quiet_hours_start": true, "quiet_hours_end": true,
		"daily_send_limit": true, "reminder_hours_before": true,
		"default_sequence": true, "discovery_fields": true, "sewio_website": true,
		"attribution_model": true, "attribution_window_days": true,
		"signup_unmatched_action": true, "tracking_link_ttl_days": true,
		"open_tracking_enabled": true, "automation_rules": true,
		"crm_event_retention_days": true, "crm_tracking_link_grace_days": true,
		"crm_webhook_receipt_retention_days": true, "crm_automation_log_retention_days": true,
		"crm_internal_notification_retention_days": true,
		"coupon_pending_redemption_ttl_minutes":    true,
	}
	parsed := map[string]any{}
	for key, raw := range req {
		if !allowed[key] {
			a.fail(w, r, invalid(key, "UNKNOWN_SETTING", "Setting is not supported."))
			return
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			a.fail(w, r, invalid(key, "INVALID", "Setting value is invalid."))
			return
		}
		switch key {
		case "timezone":
			s, _ := value.(string)
			if _, err := crm.ValidTimezone(s); err != nil {
				a.fail(w, r, invalid(key, "INVALID_TIMEZONE", "Use an IANA timezone such as Asia/Kolkata."))
				return
			}
		case "quiet_hours_start", "quiet_hours_end":
			n, ok := value.(float64)
			if !ok || n < 0 || n > 23 {
				a.fail(w, r, invalid(key, "INVALID", "Hour must be between 0 and 23."))
				return
			}
		case "daily_send_limit":
			n, ok := value.(float64)
			if !ok || n < 1 || n > 100000 {
				a.fail(w, r, invalid(key, "INVALID", "Daily send limit must be between 1 and 100000."))
				return
			}
		case "reminder_hours_before":
			n, ok := value.(float64)
			if !ok || n < 0 || n > 720 {
				a.fail(w, r, invalid(key, "INVALID", "Reminder lead time must be between 0 and 720 hours."))
				return
			}
		case "default_sequence":
			steps, ok := parseSequenceSteps(value)
			if !ok {
				a.fail(w, r, invalid(key, "INVALID_SEQUENCE", "Sequence steps need step_no, day_offset and template_key."))
				return
			}
			value = steps
		case "attribution_model":
			if value != "first_touch" && value != "last_touch" {
				a.fail(w, r, invalid(key, "INVALID", "Attribution model must be first_touch or last_touch."))
				return
			}
		case "attribution_window_days", "tracking_link_ttl_days",
			"crm_event_retention_days", "crm_tracking_link_grace_days",
			"crm_webhook_receipt_retention_days", "crm_automation_log_retention_days",
			"crm_internal_notification_retention_days":
			n, ok := value.(float64)
			if !ok || n < 1 || n > 3650 {
				a.fail(w, r, invalid(key, "INVALID", "Value must be between 1 and 3650 days."))
				return
			}
		case "coupon_pending_redemption_ttl_minutes":
			n, ok := value.(float64)
			if !ok || n < 1 || n > 525600 {
				a.fail(w, r, invalid(key, "INVALID", "Value must be between 1 and 525600 minutes."))
				return
			}
		case "signup_unmatched_action":
			if value != "record_unattributed" && value != "create_lead" {
				a.fail(w, r, invalid(key, "INVALID", "Signup unmatched action must be record_unattributed or create_lead."))
				return
			}
		case "open_tracking_enabled":
			if _, ok := value.(bool); !ok {
				a.fail(w, r, invalid(key, "INVALID", "Value must be true or false."))
				return
			}
		case "automation_rules":
			if _, ok := value.(map[string]any); !ok {
				a.fail(w, r, invalid(key, "INVALID", "Automation rules must be a JSON object."))
				return
			}
		}
		parsed[key] = value
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		for key, value := range parsed {
			raw, _ := json.Marshal(value)
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO crm_settings (key, value, updated_by, updated_at)
				VALUES ($1,$2,$3,now())
				ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_by=EXCLUDED.updated_by, updated_at=now()`,
				key, string(raw), p.User.ID); err != nil {
				return err
			}
		}
		return crmAudit(r.Context(), tx, p, "crm.settings_updated", "crm_settings", "", nil, parsed, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	settings, err := loadCRMSettings(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"settings": settings}, nil)
}

func parseSequenceSteps(value any) ([]crm.SequenceStep, bool) {
	raw, _ := json.Marshal(value)
	var steps []crm.SequenceStep
	if err := json.Unmarshal(raw, &steps); err != nil || len(steps) == 0 {
		return nil, false
	}
	seen := map[int]bool{}
	for i := range steps {
		if steps[i].StepNo <= 0 || steps[i].DayOffset < 0 || strings.TrimSpace(steps[i].TemplateKey) == "" || seen[steps[i].StepNo] {
			return nil, false
		}
		seen[steps[i].StepNo] = true
	}
	return steps, true
}

func (a *API) handleCRMListStages(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT code, name, sort_order, color, is_terminal, is_default, active
		FROM crm_pipeline_stages ORDER BY sort_order, name`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handleCRMCreateStage(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		Code       string `json:"code"`
		Name       string `json:"name"`
		SortOrder  int    `json:"sort_order"`
		Color      string `json:"color"`
		IsTerminal bool   `json:"is_terminal"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Code = strings.ToLower(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Code == "" || req.Name == "" {
		a.fail(w, r, invalid("code", "REQUIRED", "Stage code and name are required."))
		return
	}
	for _, rch := range req.Code {
		if !(rch >= 'a' && rch <= 'z' || rch >= '0' && rch <= '9' || rch == '_') {
			a.fail(w, r, invalid("code", "INVALID", "Stage code can contain lowercase letters, numbers and underscores."))
			return
		}
	}
	if req.Color == "" {
		req.Color = "slate"
	}
	var stage map[string]any
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		row, err := queryOneMap(r.Context(), tx, `
			INSERT INTO crm_pipeline_stages (code, name, sort_order, color, is_terminal)
			VALUES ($1,$2,$3,$4,$5)
			RETURNING code, name, sort_order, color, is_terminal, is_default, active`,
			req.Code, req.Name, req.SortOrder, req.Color, req.IsTerminal)
		if err != nil {
			return err
		}
		stage = row
		return crmAudit(r.Context(), tx, p, "crm.stage_created", "crm_pipeline_stage", "", nil, row, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, stage, nil)
}

func (a *API) handleCRMUpdateStage(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	var req struct {
		Name       *string `json:"name"`
		SortOrder  *int    `json:"sort_order"`
		Color      *string `json:"color"`
		IsTerminal *bool   `json:"is_terminal"`
		Active     *bool   `json:"active"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var before, after map[string]any
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		before, err = queryOneMap(r.Context(), tx, `
			SELECT code, name, sort_order, color, is_terminal, is_default, active
			FROM crm_pipeline_stages WHERE code=$1`, code)
		if err != nil {
			return err
		}
		after, err = queryOneMap(r.Context(), tx, `
			UPDATE crm_pipeline_stages SET
				name = COALESCE($2, name), sort_order = COALESCE($3, sort_order),
				color = COALESCE($4, color), is_terminal = COALESCE($5, is_terminal),
				active = COALESCE($6, active), updated_at=now()
			WHERE code=$1
			RETURNING code, name, sort_order, color, is_terminal, is_default, active`,
			code, req.Name, req.SortOrder, req.Color, req.IsTerminal, req.Active)
		if err != nil {
			return err
		}
		return crmAudit(r.Context(), tx, p, "crm.stage_updated", "crm_pipeline_stage", "", before, after, "")
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, after, nil)
}

func (a *API) handleCRMListScoringWeights(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT factor_key, label, description, weight, enabled, score_type FROM crm_scoring_weights
		WHERE score_type='fit' ORDER BY weight DESC, factor_key`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handleCRMUpdateScoringWeights(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		Weights []struct {
			FactorKey string `json:"factor_key"`
			Weight    int    `json:"weight"`
			Enabled   *bool  `json:"enabled"`
		} `json:"weights"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Weights) == 0 {
		a.fail(w, r, invalid("weights", "REQUIRED", "Provide scoring weights to update."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		for _, item := range req.Weights {
			if item.Weight < 0 || item.Weight > 100 {
				return invalid("weight", "INVALID", "Weight must be between 0 and 100.")
			}
			enabled := true
			if item.Enabled != nil {
				enabled = *item.Enabled
			}
			tag, err := tx.Exec(r.Context(), `
				UPDATE crm_scoring_weights SET weight=$2, enabled=$3, updated_by=$4, updated_at=now()
				WHERE factor_key=$1 AND score_type='fit'`, item.FactorKey, item.Weight, enabled, p.User.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return invalid("factor_key", "UNKNOWN", "Unknown scoring factor.")
			}
		}
		if err := crmAudit(r.Context(), tx, p, "crm.scoring_weights_updated", "crm_scoring_weights", "", nil, req.Weights, ""); err != nil {
			return err
		}
		// Recalculate all automatic scores in the same transaction.
		ids, err := queryMaps(r.Context(), tx, `SELECT id::text AS id FROM crm_leads WHERE score_source='auto' AND merged_into_id IS NULL`)
		if err != nil {
			return err
		}
		for _, row := range ids {
			if _, err := recalculateLeadScore(r.Context(), tx, row["id"].(string)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT factor_key, label, description, weight, enabled, score_type FROM crm_scoring_weights
		WHERE score_type='fit' ORDER BY weight DESC, factor_key`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}
