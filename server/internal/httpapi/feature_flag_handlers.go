package httpapi

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/sewio/sewio/internal/identity"
)

type featureFlag struct {
	Key            string    `json:"key"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	DefaultEnabled bool      `json:"default_enabled"`
	RolloutPercent int       `json:"rollout_percent"`
	PlanCodes      []string  `json:"plan_codes"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (a *API) handleListFeatureFlags(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT key, name, description, default_enabled, rollout_percent, plan_codes, updated_at
		FROM feature_flags ORDER BY key`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []featureFlag{}
	for rows.Next() {
		var flag featureFlag
		var raw []byte
		if err := rows.Scan(&flag.Key, &flag.Name, &flag.Description, &flag.DefaultEnabled,
			&flag.RolloutPercent, &raw, &flag.UpdatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		_ = json.Unmarshal(raw, &flag.PlanCodes)
		if flag.PlanCodes == nil {
			flag.PlanCodes = []string{}
		}
		out = append(out, flag)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleUpsertFeatureFlag(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	var req struct {
		Key            string   `json:"key"`
		Name           string   `json:"name"`
		Description    string   `json:"description"`
		DefaultEnabled bool     `json:"default_enabled"`
		RolloutPercent int      `json:"rollout_percent"`
		PlanCodes      []string `json:"plan_codes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Key = strings.TrimSpace(strings.ToLower(req.Key))
	if req.Key == "" || len(req.Key) > 80 || len(req.Name) < 2 {
		a.fail(w, r, invalid("key", "INVALID", "Flag key and name are required."))
		return
	}
	if req.RolloutPercent < 0 || req.RolloutPercent > 100 {
		a.fail(w, r, invalid("rollout_percent", "OUT_OF_RANGE", "Rollout percent must be between 0 and 100."))
		return
	}
	plans, _ := json.Marshal(req.PlanCodes)
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO feature_flags
			(key, name, description, default_enabled, rollout_percent, plan_codes, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,now())
		ON CONFLICT (key) DO UPDATE
		SET name=EXCLUDED.name, description=EXCLUDED.description,
		    default_enabled=EXCLUDED.default_enabled, rollout_percent=EXCLUDED.rollout_percent,
		    plan_codes=EXCLUDED.plan_codes, updated_at=now()`,
		req.Key, req.Name, strings.TrimSpace(req.Description), req.DefaultEnabled,
		req.RolloutPercent, plans); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"key": req.Key}, nil)
}

func (a *API) handleDeleteFeatureFlag(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	key := strings.TrimSpace(strings.ToLower(r.PathValue("key")))
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM feature_flags WHERE key=$1`, key)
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

func (a *API) handleSetTenantFeatureOverride(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	tenantID := r.PathValue("tenantID")
	key := strings.TrimSpace(strings.ToLower(r.PathValue("key")))
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO tenant_feature_overrides (tenant_id, flag_key, enabled, updated_at)
		VALUES ($1,$2,$3,now())
		ON CONFLICT (tenant_id, flag_key) DO UPDATE SET enabled=EXCLUDED.enabled, updated_at=now()`,
		tenantID, key, req.Enabled); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"tenant_id": tenantID, "key": key, "enabled": req.Enabled}, nil)
}

func featureBucket(tenantID, key string) int {
	sum := sha256.Sum256([]byte(tenantID + ":" + key))
	return int(binary.BigEndian.Uint32(sum[:4]) % 100)
}

func (a *API) handleTenantFeatures(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	tenantID := p.ActiveTenant.ID
	planCode := ""
	if p.ActiveTenant != nil {
		planCode = p.ActiveTenant.PlanCode
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT f.key, f.name, f.description, f.default_enabled, f.rollout_percent, f.plan_codes,
		       o.enabled
		FROM feature_flags f
		LEFT JOIN tenant_feature_overrides o ON o.tenant_id=$1 AND o.flag_key=f.key
		ORDER BY f.key`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var key, name, description string
		var defaultEnabled bool
		var rollout int
		var raw []byte
		var override *bool
		if err := rows.Scan(&key, &name, &description, &defaultEnabled, &rollout, &raw, &override); err != nil {
			a.fail(w, r, err)
			return
		}
		var plans []string
		_ = json.Unmarshal(raw, &plans)
		enabled := defaultEnabled
		source := "default"
		for _, plan := range plans {
			if planCode != "" && strings.EqualFold(plan, planCode) {
				enabled = true
				source = "plan"
				break
			}
		}
		if rollout > 0 && featureBucket(tenantID, key) < rollout {
			enabled = true
			source = "rollout"
		}
		if override != nil {
			enabled = *override
			source = "override"
		}
		out = append(out, map[string]any{"key": key, "name": name, "description": description,
			"enabled": enabled, "source": source})
	}
	writeData(w, http.StatusOK, out, nil)
}
