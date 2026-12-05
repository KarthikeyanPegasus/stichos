package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/database"
)

type teamMember struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	DisplayName string     `json:"display_name"`
	Role        string     `json:"role"`
	CreatedAt   time.Time  `json:"created_at"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
}

type teamInvite struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	DisplayName string     `json:"display_name"`
	Role        string     `json:"role"`
	ExpiresAt   time.Time  `json:"expires_at"`
	CreatedAt   time.Time  `json:"created_at"`
	EmailStatus string     `json:"email_status"`
	LastSentAt  *time.Time `json:"last_sent_at,omitempty"`
}

func (a *API) customerRole(r *http.Request, tenantID, accountID string) string {
	var role string
	_ = a.pool.QueryRow(r.Context(), `
		SELECT role FROM customer_accounts WHERE tenant_id = $1 AND id = $2 AND status = 'active'`,
		tenantID, accountID).Scan(&role)
	return role
}

func (a *API) handleStorefrontTeam(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	accountID, customerID, ok := a.requireCustomerSession(w, r, tenantID)
	if !ok {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, email::text, display_name, role, created_at, last_login_at
		FROM customer_accounts
		WHERE tenant_id = $1 AND customer_id = $2 AND status = 'active'
		ORDER BY created_at`, tenantID, customerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	members := []teamMember{}
	for rows.Next() {
		var member teamMember
		if err := rows.Scan(&member.ID, &member.Email, &member.DisplayName, &member.Role,
			&member.CreatedAt, &member.LastLoginAt); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		members = append(members, member)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	invites := []teamInvite{}
	if a.customerRole(r, tenantID, accountID) == "owner" {
		rows, err := a.pool.Query(r.Context(), `
			SELECT ci.id, ci.email::text, ci.display_name, ci.role, ci.expires_at, ci.created_at,
			       COALESCE((SELECT be.status FROM buyer_email_outbox be
			         WHERE be.tenant_id=ci.tenant_id AND lower(be.to_email::text)=lower(ci.email::text)
			           AND be.template_key='buyer.team_invite'
			         ORDER BY be.created_at DESC LIMIT 1),'not_queued'),
			       (SELECT be.created_at FROM buyer_email_outbox be
			         WHERE be.tenant_id=ci.tenant_id AND lower(be.to_email::text)=lower(ci.email::text)
			           AND be.template_key='buyer.team_invite'
			         ORDER BY be.created_at DESC LIMIT 1)
			FROM customer_account_invites ci
			WHERE ci.tenant_id = $1 AND ci.customer_id = $2 AND ci.accepted_at IS NULL AND ci.expires_at > now()
			ORDER BY ci.created_at DESC`, tenantID, customerID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		for rows.Next() {
			var invite teamInvite
			if err := rows.Scan(&invite.ID, &invite.Email, &invite.DisplayName, &invite.Role,
				&invite.ExpiresAt, &invite.CreatedAt, &invite.EmailStatus, &invite.LastSentAt); err != nil {
				rows.Close()
				a.fail(w, r, err)
				return
			}
			invites = append(invites, invite)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	writeData(w, http.StatusOK, map[string]any{
		"members": members,
		"invites": invites,
		"role":    a.customerRole(r, tenantID, accountID),
	}, nil)
}

func (a *API) handleStorefrontTeamInvite(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	accountID, customerID, ok := a.requireCustomerSession(w, r, tenantID)
	if !ok {
		return
	}
	if a.customerRole(r, tenantID, accountID) != "owner" {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "Only an account owner can invite teammates.")
		return
	}
	var req struct {
		Email       string `json:"email"`
		DisplayName string `json:"display_name"`
		Role        string `json:"role"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	req.Role = strings.ToLower(strings.TrimSpace(req.Role))
	if req.Email == "" || !emailPattern.MatchString(req.Email) {
		a.fail(w, r, invalid("email", "INVALID", "Enter a valid email address."))
		return
	}
	if req.DisplayName == "" {
		req.DisplayName = strings.Split(req.Email, "@")[0]
	}
	if req.Role == "" {
		req.Role = "buyer"
	}
	if req.Role != "owner" && req.Role != "buyer" && req.Role != "viewer" {
		a.fail(w, r, invalid("role", "INVALID", "Choose owner, buyer or viewer."))
		return
	}
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT EXISTS (SELECT 1 FROM customer_accounts WHERE tenant_id = $1 AND lower(email) = lower($2))`,
		tenantID, req.Email).Scan(&exists); err != nil {
		a.fail(w, r, err)
		return
	}
	if exists {
		writeError(w, r, http.StatusConflict, "ACCOUNT_EXISTS", "This email already has an account.")
		return
	}
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	expires := time.Now().Add(7 * 24 * time.Hour)
	var inviteID string
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO customer_account_invites
			(tenant_id, customer_id, email, display_name, role, token_hash, invited_by, expires_at)
		VALUES ($1,$2,$3::citext,$4,$5,$6,$7,$8)
		ON CONFLICT DO NOTHING
		RETURNING id`,
		tenantID, customerID, req.Email, req.DisplayName, req.Role, hash, accountID, expires).Scan(&inviteID)
	if err == pgx.ErrNoRows {
		writeError(w, r, http.StatusConflict, "INVITE_EXISTS", "An invitation is already pending for this email.")
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var invitedBy string
	_ = a.pool.QueryRow(r.Context(), `
		SELECT display_name FROM customer_accounts WHERE tenant_id = $1 AND id = $2`,
		tenantID, accountID).Scan(&invitedBy)
	supplier, slug := a.storefrontIdentity(r.Context(), tenantID)
	_ = a.enqueueBuyerEmail(r.Context(), tenantID, customerID, req.Email, "buyer.team_invite", map[string]any{
		"token": token, "supplier": supplier, "slug": slug, "invited_by": invitedBy,
	})
	response := map[string]any{
		"id": inviteID, "email": req.Email, "role": req.Role, "expires_at": expires,
	}
	if a.cfg.ExposeDevTokens {
		response["invite_token"] = token
	}
	writeData(w, http.StatusCreated, response, nil)
}

func (a *API) handleStorefrontAcceptInvite(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Token    string `json:"token"`
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Token = strings.TrimSpace(req.Token)
	req.Name = strings.TrimSpace(req.Name)
	if req.Token == "" {
		a.fail(w, r, invalid("token", "REQUIRED", "The invitation link is invalid."))
		return
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		a.fail(w, r, invalid("password", "WEAK", "Use at least 8 characters for your password."))
		return
	}
	passwordHash, err := auth.HashPassword(req.Password)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var customerID, email, displayName, role, inviteID string
	err = a.pool.QueryRow(r.Context(), `
		SELECT id, customer_id, email::text, display_name, role
		FROM customer_account_invites
		WHERE tenant_id = $1 AND token_hash = $2 AND accepted_at IS NULL AND expires_at > now()`,
		tenantID, auth.HashToken(req.Token)).Scan(&inviteID, &customerID, &email, &displayName, &role)
	if err != nil {
		a.fail(w, r, invalid("token", "INVALID", "This invitation has expired. Ask for a new one."))
		return
	}
	if req.Name != "" {
		displayName = req.Name
	}
	var accountID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO customer_accounts (tenant_id, customer_id, email, password_hash, display_name, role)
			VALUES ($1,$2,$3::citext,$4,$5,$6) RETURNING id`,
			tenantID, customerID, email, passwordHash, displayName, role).Scan(&accountID); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `
			UPDATE customer_account_invites SET accepted_at = now() WHERE id = $1`, inviteID)
		return err
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			a.fail(w, r, errNotFound)
			return
		}
		a.fail(w, r, err)
		return
	}
	if err := a.issueCustomerSession(r.Context(), w, r, tenantID, accountID, slug); err != nil {
		a.fail(w, r, err)
		return
	}
	view, err := a.loadCustomerAccount(r.Context(), tenantID, accountID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, view, nil)
}

func (a *API) handleStorefrontTeamUpdate(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	accountID, _, ok := a.requireCustomerSession(w, r, tenantID)
	if !ok {
		return
	}
	if a.customerRole(r, tenantID, accountID) != "owner" {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "Only an account owner can manage the team.")
		return
	}
	memberID := strings.TrimSpace(r.PathValue("accountID"))
	if _, err := uuid.Parse(memberID); err != nil || memberID == accountID {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Role string `json:"role"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Role = strings.ToLower(strings.TrimSpace(req.Role))
	if req.Role != "owner" && req.Role != "buyer" && req.Role != "viewer" {
		a.fail(w, r, invalid("role", "INVALID", "Choose owner, buyer or viewer."))
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE customer_accounts SET role = $3
		WHERE tenant_id = $1 AND id = $2 AND status = 'active'`, tenantID, memberID, req.Role)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}

func (a *API) handleStorefrontTeamRemove(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	accountID, _, ok := a.requireCustomerSession(w, r, tenantID)
	if !ok {
		return
	}
	if a.customerRole(r, tenantID, accountID) != "owner" {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "Only an account owner can manage the team.")
		return
	}
	memberID := strings.TrimSpace(r.PathValue("accountID"))
	if _, err := uuid.Parse(memberID); err != nil || memberID == accountID {
		a.fail(w, r, errNotFound)
		return
	}
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE customer_accounts SET status = 'disabled'
			WHERE tenant_id = $1 AND id = $2 AND status = 'active'`, tenantID, memberID); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `
			UPDATE customer_sessions SET revoked_at = now()
			WHERE tenant_id = $1 AND account_id = $2 AND revoked_at IS NULL`, tenantID, memberID)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "removed"}, nil)
}

func (a *API) handleStorefrontResendTeamInvite(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	accountID, customerID, ok := a.requireCustomerSession(w, r, tenantID)
	if !ok {
		return
	}
	if a.customerRole(r, tenantID, accountID) != "owner" {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "Only an account owner can resend invitations.")
		return
	}
	inviteID := r.PathValue("inviteID")
	var email, displayName, role string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT email::text, display_name, role FROM customer_account_invites
		WHERE tenant_id=$1 AND customer_id=$2 AND id=$3 AND accepted_at IS NULL`,
		tenantID, customerID, inviteID).Scan(&email, &displayName, &role); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	expires := time.Now().Add(7 * 24 * time.Hour)
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE customer_account_invites SET token_hash=$4, expires_at=$5
		WHERE tenant_id=$1 AND customer_id=$2 AND id=$3 AND accepted_at IS NULL`,
		tenantID, customerID, inviteID, hash, expires)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	var invitedBy string
	_ = a.pool.QueryRow(r.Context(), `SELECT display_name FROM customer_accounts WHERE tenant_id=$1 AND id=$2`,
		tenantID, accountID).Scan(&invitedBy)
	supplier, storeSlug := a.storefrontIdentity(r.Context(), tenantID)
	_ = a.enqueueBuyerEmail(r.Context(), tenantID, customerID, email, "buyer.team_invite", map[string]any{
		"token": token, "supplier": supplier, "slug": storeSlug, "invited_by": invitedBy,
	})
	response := map[string]any{"id": inviteID, "email": email, "role": role,
		"expires_at": expires, "status": "resent"}
	if a.cfg.ExposeDevTokens {
		response["invite_token"] = token
	}
	writeData(w, http.StatusOK, response, nil)
}

func (a *API) handleStorefrontRevokeTeamInvite(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	accountID, customerID, ok := a.requireCustomerSession(w, r, tenantID)
	if !ok {
		return
	}
	if a.customerRole(r, tenantID, accountID) != "owner" {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "Only an account owner can revoke invitations.")
		return
	}
	inviteID := r.PathValue("inviteID")
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM customer_account_invites
		WHERE tenant_id=$1 AND customer_id=$2 AND id=$3 AND accepted_at IS NULL`,
		tenantID, customerID, inviteID)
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
