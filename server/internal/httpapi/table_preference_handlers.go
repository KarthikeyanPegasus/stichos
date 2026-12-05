package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleGetTablePreference(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		a.fail(w, r, errNotFound)
		return
	}
	var raw []byte
	err := a.pool.QueryRow(r.Context(), `
		SELECT columns FROM user_table_preferences WHERE tenant_id=$1 AND user_id=$2 AND table_key=$3`,
		p.ActiveTenant.ID, p.User.ID, key).Scan(&raw)
	if err != nil {
		writeData(w, http.StatusOK, map[string]any{"columns": nil}, nil)
		return
	}
	var columns []string
	_ = json.Unmarshal(raw, &columns)
	writeData(w, http.StatusOK, map[string]any{"columns": columns}, nil)
}

func (a *API) handleSetTablePreference(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" || len(key) > 80 {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Columns []string `json:"columns"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Columns) > 50 {
		a.fail(w, r, invalid("columns", "OUT_OF_RANGE", "At most 50 columns can be saved."))
		return
	}
	raw, _ := json.Marshal(req.Columns)
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO user_table_preferences (tenant_id, user_id, table_key, columns, updated_at)
		VALUES ($1,$2,$3,$4,now())
		ON CONFLICT (tenant_id, user_id, table_key)
		DO UPDATE SET columns=EXCLUDED.columns, updated_at=now()`,
		p.ActiveTenant.ID, p.User.ID, key, raw); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "saved"}, nil)
}
