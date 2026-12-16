package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/partners"
)

const (
	sessionCookie = "stitchos_session"
	csrfCookie    = "stitchos_csrf"
)

type authResponse struct {
	SessionToken      string                    `json:"session_token"`
	ExpiresAt         time.Time                 `json:"expires_at"`
	User              identity.User             `json:"user"`
	ActiveTenant      *identity.TenantSummary   `json:"active_tenant,omitempty"`
	Membership        *identity.MembershipView  `json:"membership,omitempty"`
	Memberships       []identity.MembershipView `json:"memberships"`
	Permissions       []string                  `json:"permissions"`
	Features          map[string]bool           `json:"features,omitempty"`
	VerificationToken string                    `json:"verification_token,omitempty"`
}

func newAuthResponse(token string, p identity.Principal) authResponse {
	return authResponse{
		SessionToken: token,
		ExpiresAt:    p.ExpiresAt,
		User:         p.User,
		ActiveTenant: p.ActiveTenant,
		Membership:   p.Membership,
		Memberships:  p.Memberships,
		Permissions:  p.Permissions,
		Features:     p.Features,
	}
}

func (a *API) setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	csrf, _ := auth.RandomToken(32)
	domain := a.cookieDomain(r)
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookie,
		Value:    csrf,
		Path:     "/",
		Domain:   domain,
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: false,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Domain:   domain,
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *API) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	domain := a.cookieDomain(r)
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookie,
		Value:    "",
		Path:     "/",
		Domain:   domain,
		MaxAge:   -1,
		HttpOnly: false,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		Domain:   domain,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

type registerRequest struct {
	Email            string `json:"email"`
	Password         string `json:"password"`
	DisplayName      string `json:"display_name"`
	BusinessName     string `json:"business_name"`
	ReferralCode     string `json:"referral_code"`
	AttributionToken string `json:"attribution_token"`
	CouponCode       string `json:"coupon_code"`
}

func (a *API) handleRegister(w http.ResponseWriter, r *http.Request) {
	if !a.cfg.AllowSignup {
		a.fail(w, r, identity.ErrSignupDisabled)
		return
	}
	var req registerRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if strings.TrimSpace(req.Email) == "" {
		a.fail(w, r, invalid("email", "REQUIRED", "Email is required."))
		return
	}
	if req.Password == "" {
		a.fail(w, r, invalid("password", "REQUIRED", "Password is required."))
		return
	}
	req.ReferralCode = strings.ToUpper(strings.TrimSpace(req.ReferralCode))
	if req.ReferralCode != "" {
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM partners WHERE upper(code)=$1 AND status='active')`,
			req.ReferralCode).Scan(&exists); err != nil {
			a.fail(w, r, err)
			return
		}
		if !exists {
			a.fail(w, r, invalid("referral_code", "NOT_FOUND", "Referral code is invalid or inactive."))
			return
		}
	}

	token, principal, err := a.identity.Register(r.Context(), identity.RegisterInput{
		Email:        req.Email,
		Password:     req.Password,
		DisplayName:  req.DisplayName,
		BusinessName: req.BusinessName,
	}, r.UserAgent(), hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs)))
	if err != nil {
		_ = audit.Record(r.Context(), a.pool, audit.Entry{
			Action: "auth.login_failed", EntityType: "auth",
			IPHash:   hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs)),
			Metadata: map[string]any{"email_hash": hashIP(strings.ToLower(req.Email)), "source": "staff"},
		})
		a.fail(w, r, err)
		return
	}
	if req.ReferralCode != "" {
		_ = partners.Attribute(r.Context(), a.pool, principal.ActiveTenant.ID, req.ReferralCode)
	}
	// Signup attribution and coupon application never block registration.
	attrToken := strings.TrimSpace(req.AttributionToken)
	if attrToken == "" {
		if c, err := r.Cookie("sewio_satt"); err == nil {
			attrToken = strings.TrimSpace(c.Value)
		}
	}
	if principal.ActiveTenant != nil {
		a.attributeCRMSignup(r.Context(), crmSignupInput{
			UserID: principal.User.ID, TenantID: principal.ActiveTenant.ID,
			Email: principal.User.Email, DisplayName: principal.User.DisplayName,
			BusinessName: req.BusinessName, AttributionToken: attrToken,
			CouponCode: req.CouponCode, RegistrationSource: "email_password",
		})
	}
	a.setSessionCookie(w, r, token, principal.ExpiresAt)
	response := newAuthResponse(token, principal)
	if a.cfg.ExposeDevTokens {
		if verificationToken, err := a.createVerificationToken(r, principal.User.ID, principal.User.Email); err == nil {
			response.VerificationToken = verificationToken
		}
	}
	writeData(w, http.StatusCreated, response, nil)
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	MFA      string `json:"mfa_code"`
}

func (a *API) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if strings.TrimSpace(req.Email) == "" || req.Password == "" {
		a.fail(w, r, invalid("credentials", "REQUIRED", "Email and password are required."))
		return
	}
	if !a.allowLoginAttempt(r.Context(), req.Email) {
		writeError(w, r, http.StatusTooManyRequests, "RATE_LIMITED", "Too many sign-in attempts. Try again shortly.")
		return
	}
	token, principal, err := a.identity.Login(r.Context(), identity.LoginInput{
		Email: req.Email, Password: req.Password, MFA: req.MFA,
	}, r.UserAgent(), hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs)))
	if err != nil {
		_ = audit.Record(r.Context(), a.pool, audit.Entry{
			Action: "auth.login_failed", EntityType: "auth",
			IPHash:   hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs)),
			Metadata: map[string]any{"email_hash": hashIP(strings.ToLower(req.Email)), "source": "staff"},
		})
		a.fail(w, r, err)
		return
	}
	a.setSessionCookie(w, r, token, principal.ExpiresAt)
	writeData(w, http.StatusOK, newAuthResponse(token, principal), nil)
}

func (a *API) handleLogout(w http.ResponseWriter, r *http.Request) {
	token := bearerToken(r)
	if token == "" {
		if c, err := r.Cookie(sessionCookie); err == nil {
			if !validCSRF(r) {
				writeError(w, r, http.StatusForbidden, "CSRF_INVALID", "A valid CSRF token is required.")
				return
			}
			token = c.Value
		}
	}
	if token != "" {
		if principal, err := a.identity.Authenticate(r.Context(), token); err == nil {
			_ = a.identity.Logout(r.Context(), principal.SessionID)
		}
	}
	a.clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) handleRefresh(w http.ResponseWriter, r *http.Request) {
	token := bearerToken(r)
	if token == "" {
		if c, err := r.Cookie(sessionCookie); err == nil {
			if !validCSRF(r) {
				writeError(w, r, http.StatusForbidden, "CSRF_INVALID", "A valid CSRF token is required.")
				return
			}
			token = c.Value
		}
	}
	if token == "" {
		a.fail(w, r, identity.ErrUnauthenticated)
		return
	}
	principal, err := a.identity.Authenticate(r.Context(), token)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	newToken, refreshed, err := a.identity.RotateSession(r.Context(), principal.SessionID, r.UserAgent(), hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs)))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.setSessionCookie(w, r, newToken, refreshed.ExpiresAt)
	writeData(w, http.StatusOK, newAuthResponse(newToken, refreshed), nil)
}

func (a *API) handleMe(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	payload := map[string]any{
		"user":           p.User,
		"active_tenant":  p.ActiveTenant,
		"membership":     p.Membership,
		"memberships":    p.Memberships,
		"permissions":    p.Permissions,
		"features":       p.Features,
		"platform_admin": p.PlatformAdmin,
		"expires_at":     p.ExpiresAt,
	}
	if p.ImpersonatedBy != nil {
		payload["impersonating"] = true
		payload["impersonated_by"] = p.ImpersonatedBy
		payload["impersonation_reason"] = p.ImpersonationReason
		payload["impersonation_expires_at"] = p.ImpersonationExpiresAt
	}
	writeData(w, http.StatusOK, payload, nil)
}

type selectTenantRequest struct {
	TenantID string `json:"tenant_id"`
}

func (a *API) handleSelectTenant(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var req selectTenantRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.TenantID); err != nil {
		a.fail(w, r, invalid("tenant_id", "INVALID_UUID", "Workspace id is invalid."))
		return
	}
	updated, err := a.identity.SelectTenant(r.Context(), p, req.TenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"active_tenant": updated.ActiveTenant,
		"membership":    updated.Membership,
		"permissions":   updated.Permissions,
		"features":      updated.Features,
	}, nil)
}

func (a *API) handleAuthConfig(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, map[string]bool{
		"google_sso_enabled": a.cfg.GoogleEnabled(),
		"allow_signup":       a.cfg.AllowSignup,
	}, nil)
}

// handlePublicTenant resolves a company slug for the public company login URL.
func (a *API) handlePublicTenant(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	if slug == "" || len(slug) > 80 {
		a.fail(w, r, errNotFound)
		return
	}
	var name, status string
	err := a.pool.QueryRow(r.Context(), `
		SELECT display_name, status FROM tenants
		WHERE slug = $1 AND status <> 'closed'`, slug).Scan(&name, &status)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"slug": slug, "name": name, "status": status}, nil)
}
