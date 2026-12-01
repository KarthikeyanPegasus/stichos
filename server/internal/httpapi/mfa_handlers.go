package httpapi

import (
	"net/http"

	"github.com/pquerna/otp/totp"
	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleMFASetup(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if p.User.MFAEnabled {
		writeError(w, r, http.StatusConflict, "MFA_ENABLED", "Multi-factor authentication is already enabled.")
		return
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "Sewio", AccountName: p.User.Email})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	sealed, err := a.sealer.Seal([]byte(key.Secret()))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `UPDATE users SET mfa_secret=$2 WHERE id=$1`, p.User.ID, sealed); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"secret": key.Secret(), "otpauth_url": key.URL()}, nil)
}

func (a *API) handleMFAEnable(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var req struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var secret *string
	if err := a.pool.QueryRow(r.Context(), `SELECT mfa_secret FROM users WHERE id=$1`, p.User.ID).Scan(&secret); err != nil || secret == nil {
		a.fail(w, r, invalid("code", "SETUP_REQUIRED", "Start MFA setup first."))
		return
	}
	plain, err := a.sealer.Open([]byte(*secret))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !totp.Validate(req.Code, string(plain)) {
		a.fail(w, r, identity.ErrInvalidMFACode)
		return
	}
	// Re-seal legacy plaintext secrets the first time MFA is confirmed.
	sealed, err := a.sealer.Seal(plain)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `UPDATE users SET mfa_enabled=true, mfa_secret=$2 WHERE id=$1`, p.User.ID, sealed); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.RecordPool(r.Context(), a.pool, audit.Entry{
		ActorUserID: &p.User.ID, Action: "auth.mfa_enabled", EntityType: "user", EntityID: &p.User.ID,
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusOK, map[string]string{"status": "enabled"}, nil)
}

func (a *API) handleMFADisable(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var req struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var hash *string
	if err := a.pool.QueryRow(r.Context(), `SELECT password_hash FROM users WHERE id=$1`, p.User.ID).Scan(&hash); err != nil || hash == nil {
		a.fail(w, r, invalid("password", "INVALID", "Password verification is required."))
		return
	}
	if !auth.CheckPassword(*hash, req.Password) {
		a.fail(w, r, identity.ErrInvalidCredentials)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `UPDATE users SET mfa_enabled=false, mfa_secret=NULL WHERE id=$1`, p.User.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "disabled"}, nil)
}
