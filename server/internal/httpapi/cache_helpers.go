package httpapi

import (
	"encoding/json"
	"net/http"
)

// serveCached writes a cached JSON envelope when available. Cache keys must be
// tenant- or platform-scoped and include every input that changes the response.
func (a *API) serveCached(w http.ResponseWriter, r *http.Request, key string) bool {
	if a.cache == nil || a.cfg.CacheTTL <= 0 {
		return false
	}
	payload, ok := a.cache.Get(r.Context(), key)
	if !ok {
		return false
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Cache", "HIT")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
	return true
}

// writeCachedJSON marshals and caches the standard response envelope.
func (a *API) writeCachedJSON(w http.ResponseWriter, r *http.Request, key string, status int, data any, meta map[string]any) {
	payload, err := json.Marshal(envelope{Data: data, Meta: meta})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if a.cache != nil && a.cfg.CacheTTL > 0 {
		_ = a.cache.Set(r.Context(), key, payload, a.cfg.CacheTTL)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Cache", "MISS")
	w.WriteHeader(status)
	_, _ = w.Write(payload)
}
