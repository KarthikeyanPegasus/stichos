package httpapi

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/identity"
)

type startImpersonationRequest struct {
	TenantID string `json:"tenant_id"`
	Reason   string `json:"reason"`
	Minutes  int    `json:"minutes"`
}

func (a *API) handleStartImpersonation(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	var req startImpersonationRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.TenantID = strings.TrimSpace(req.TenantID)
	if _, err := uuid.Parse(req.TenantID); err != nil {
		a.fail(w, r, invalid("tenant_id", "INVALID_UUID", "Workspace id is invalid."))
		return
	}
	token, principal, err := a.identity.StartImpersonation(
		r.Context(), p, req.TenantID, req.Reason, req.Minutes, r.UserAgent(), hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs)))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{
		"session_token":        token,
		"expires_at":           principal.ExpiresAt,
		"tenant":               principal.ActiveTenant,
		"impersonated_by":      principal.ImpersonatedBy,
		"impersonation_reason": principal.ImpersonationReason,
	}, nil)
}

func (a *API) handleEndImpersonation(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if p.ImpersonatedBy == nil {
		writeError(w, r, http.StatusConflict, "NOT_IMPERSONATING", "This session is not impersonating a workspace.")
		return
	}
	if err := a.identity.EndImpersonation(r.Context(), p); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "ended"}, nil)
}

func (a *API) handleListImpersonationEvents(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !a.requirePlatformAdmin(w, r, p) {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT al.id, al.tenant_id, t.display_name, al.actor_user_id, u.email,
		       al.action, COALESCE(al.reason,''), al.created_at, al.metadata
		FROM audit_logs al
		LEFT JOIN tenants t ON t.id = al.tenant_id
		LEFT JOIN users u ON u.id = al.actor_user_id
		WHERE al.action LIKE 'platform.impersonation.%'
		ORDER BY al.created_at DESC LIMIT 200`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, action, reason string
		var tenantID, tenantName, actorID, actorEmail *string
		var createdAt interface{}
		var metadata []byte
		if err := rows.Scan(&id, &tenantID, &tenantName, &actorID, &actorEmail,
			&action, &reason, &createdAt, &metadata); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{
			"id": id, "tenant_id": tenantID, "tenant_name": tenantName,
			"actor_user_id": actorID, "actor_email": actorEmail,
			"action": action, "reason": reason, "created_at": createdAt,
		})
	}
	writeData(w, http.StatusOK, out, nil)
}
