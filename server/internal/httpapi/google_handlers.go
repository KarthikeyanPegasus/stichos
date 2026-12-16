package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sewio/sewio/internal/auth"
)

// handleGoogleStart begins the OIDC authorization-code flow with PKCE. The
// state and verifier are stored server-side (hashed state, short expiry) so the
// callback is single-use and cannot be replayed.
func (a *API) handleGoogleStart(w http.ResponseWriter, r *http.Request) {
	if !a.cfg.GoogleEnabled() || a.google == nil {
		writeError(w, r, http.StatusServiceUnavailable, "GOOGLE_SSO_DISABLED", "Google sign-in is not configured.")
		return
	}

	state, err := auth.RandomToken(32)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	verifier, err := auth.RandomToken(32)
	if err != nil {
		a.fail(w, r, err)
		return
	}

	redirectPath := sanitizeRedirectPath(r.URL.Query().Get("redirect"))
	businessName := strings.TrimSpace(r.URL.Query().Get("business_name"))
	if len(businessName) > 200 {
		businessName = businessName[:200]
	}
	attributionToken := strings.TrimSpace(r.URL.Query().Get("satt"))
	if attributionToken == "" {
		if c, err := r.Cookie("sewio_satt"); err == nil {
			attributionToken = strings.TrimSpace(c.Value)
		}
	}
	if len(attributionToken) > 200 {
		attributionToken = ""
	}
	couponCode := strings.TrimSpace(r.URL.Query().Get("coupon"))
	if couponCode == "" {
		couponCode = strings.TrimSpace(r.URL.Query().Get("coupon_code"))
	}
	if len(couponCode) > 80 {
		couponCode = ""
	}

	_, err = a.pool.Exec(r.Context(), `
		INSERT INTO oauth_states (state_hash, code_verifier, intent, business_name, redirect_path, expires_at, attribution_token, coupon_code)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6, NULLIF($7, ''), NULLIF($8, ''))`,
		auth.HashToken(state), verifier, "login", businessName, redirectPath, time.Now().Add(10*time.Minute),
		attributionToken, couponCode,
	)
	if err != nil {
		a.fail(w, r, err)
		return
	}

	http.Redirect(w, r, a.google.AuthCodeURL(state, auth.PKCEChallenge(verifier)), http.StatusFound)
}

func (a *API) handleGoogleCallback(w http.ResponseWriter, r *http.Request) {
	if !a.cfg.GoogleEnabled() || a.google == nil || a.verifier == nil {
		writeError(w, r, http.StatusServiceUnavailable, "GOOGLE_SSO_DISABLED", "Google sign-in is not configured.")
		return
	}
	wantsJSON := strings.Contains(r.Header.Get("Accept"), "application/json") || r.URL.Query().Get("format") == "json"

	if e := r.URL.Query().Get("error"); e != "" {
		a.googleFailure(w, r, wantsJSON, "Google sign-in was cancelled.", nil)
		return
	}
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	if code == "" || state == "" {
		a.googleFailure(w, r, wantsJSON, "Google sign-in response was incomplete.", nil)
		return
	}

	var (
		verifier         string
		businessName     *string
		redirectPath     string
		attributionToken *string
		couponCode       *string
	)
	err := a.pool.QueryRow(r.Context(), `
		UPDATE oauth_states
		SET consumed_at = now()
		WHERE state_hash = $1 AND consumed_at IS NULL AND expires_at > now()
		RETURNING code_verifier, business_name, COALESCE(redirect_path, ''), attribution_token, coupon_code`,
		auth.HashToken(state),
	).Scan(&verifier, &businessName, &redirectPath, &attributionToken, &couponCode)
	if err != nil {
		a.googleFailure(w, r, wantsJSON, "This sign-in link is invalid or has expired. Please try again.", err)
		return
	}

	idToken, err := a.google.Exchange(r.Context(), code, verifier)
	if err != nil {
		a.googleFailure(w, r, wantsJSON, "Google token exchange failed. Please try again.", err)
		return
	}
	claims, err := a.verifier.Verify(r.Context(), idToken)
	if err != nil {
		if errors.Is(err, auth.ErrEmailNotVerified) {
			a.googleFailure(w, r, wantsJSON, "Your Google account email is not verified.", err)
			return
		}
		a.googleFailure(w, r, wantsJSON, "Google identity could not be verified.", err)
		return
	}

	name := ""
	if businessName != nil {
		name = *businessName
	}
	token, principal, err := a.identity.LoginWithGoogle(r.Context(), claims, name, r.UserAgent(), hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs)))
	if err != nil {
		a.googleFailure(w, r, wantsJSON, "We could not complete sign-in. Please try again.", err)
		return
	}

	// Attribute a newly provisioned Google signup to the CRM once per tenant.
	if principal.ActiveTenant != nil {
		var isNewTenant bool
		var existingAttribution bool
		_ = a.pool.QueryRow(r.Context(), `SELECT created_at > now() - interval '5 minutes' FROM tenants WHERE id=$1`, principal.ActiveTenant.ID).Scan(&isNewTenant)
		_ = a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM crm_signup_attributions WHERE tenant_id=$1)`, principal.ActiveTenant.ID).Scan(&existingAttribution)
		if isNewTenant && !existingAttribution {
			tokenStr, couponStr := "", ""
			if attributionToken != nil {
				tokenStr = *attributionToken
			}
			if couponCode != nil {
				couponStr = *couponCode
			}
			if tokenStr == "" {
				if c, err := r.Cookie("sewio_satt"); err == nil {
					tokenStr = strings.TrimSpace(c.Value)
				}
			}
			a.attributeCRMSignup(r.Context(), crmSignupInput{
				UserID: principal.User.ID, TenantID: principal.ActiveTenant.ID,
				Email: principal.User.Email, DisplayName: principal.User.DisplayName,
				BusinessName: name, AttributionToken: tokenStr, CouponCode: couponStr,
				RegistrationSource: "google_sso",
			})
		}
	}
	a.setSessionCookie(w, r, token, principal.ExpiresAt)
	if wantsJSON {
		writeData(w, http.StatusOK, newAuthResponse(token, principal), nil)
		return
	}

	http.Redirect(w, r, a.frontendURL(redirectPath), http.StatusFound)
}

func (a *API) googleFailure(w http.ResponseWriter, r *http.Request, wantsJSON bool, message string, cause error) {
	if cause != nil {
		slog.WarnContext(r.Context(), "google sso failed", "error", cause, "correlation_id", correlationID(r.Context()))
	}
	if wantsJSON {
		writeError(w, r, http.StatusUnauthorized, "GOOGLE_SSO_FAILED", message)
		return
	}
	u, _ := url.Parse(a.cfg.FrontendURL + "/login")
	q := u.Query()
	q.Set("error", "sso_failed")
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (a *API) frontendURL(path string) string {
	if path == "" {
		path = "/auth/callback?status=ok"
	}
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		path = "/"
	}
	return a.cfg.FrontendURL + path
}

func sanitizeRedirectPath(path string) string {
	if path == "" {
		return "/auth/callback?status=ok"
	}
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.Contains(path, "\\") || len(path) > 300 {
		return "/auth/callback?status=ok"
	}
	return path
}
