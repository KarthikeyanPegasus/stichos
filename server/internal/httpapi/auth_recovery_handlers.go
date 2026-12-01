package httpapi

import (
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) createVerificationToken(r *http.Request, userID, email string) (string, error) {
	token, err := auth.RandomToken(32)
	if err != nil {
		return "", err
	}
	_, err = a.pool.Exec(r.Context(), `
		INSERT INTO email_verification_tokens (user_id, email, token_hash, expires_at)
		VALUES ($1,$2,$3,now() + interval '24 hours')`,
		userID, email, auth.HashToken(token))
	return token, err
}

func (a *API) handleVerifyEmailRequest(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if p.User.EmailVerified {
		writeData(w, http.StatusOK, map[string]any{"status": "already_verified"}, nil)
		return
	}
	token, err := a.createVerificationToken(r, p.User.ID, p.User.Email)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	data := map[string]any{"status": "sent"}
	if a.cfg.ExposeDevTokens {
		data["verification_token"] = token
	}
	writeData(w, http.StatusOK, data, nil)
}

func (a *API) handleVerifyEmail(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if strings.TrimSpace(req.Token) == "" {
		a.fail(w, r, invalid("token", "REQUIRED", "Verification token is required."))
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var id, userID string
		if err := tx.QueryRow(r.Context(), `
			SELECT id, user_id FROM email_verification_tokens
			WHERE token_hash=$1 AND used_at IS NULL AND expires_at > now()
			FOR UPDATE`, auth.HashToken(req.Token)).Scan(&id, &userID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE users SET email_verified_at=now() WHERE id=$1 AND email_verified_at IS NULL`, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE email_verification_tokens SET used_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			ActorUserID: &userID, Action: "auth.email_verified", EntityType: "user", EntityID: &userID,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			writeError(w, r, http.StatusUnprocessableEntity, "INVALID_TOKEN", "This verification link is invalid or has expired.")
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "verified"}, nil)
}

func (a *API) handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	email := auth.NormalizeEmail(req.Email)
	if email == "" {
		a.fail(w, r, invalid("email", "REQUIRED", "Email is required."))
		return
	}
	data := map[string]any{"status": "sent"}
	var userID string
	var status string
	err := a.pool.QueryRow(r.Context(), `SELECT id, status FROM users WHERE email=$1`, email).Scan(&userID, &status)
	if err == nil && status == "active" {
		token, err := auth.RandomToken(32)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if _, err := a.pool.Exec(r.Context(), `
			INSERT INTO password_reset_tokens (user_id, token_hash, expires_at)
			VALUES ($1,$2,now() + interval '1 hour')`, userID, auth.HashToken(token)); err != nil {
			a.fail(w, r, err)
			return
		}
		if a.cfg.ExposeDevTokens {
			data["reset_token"] = token
			data["reset_url"] = a.cfg.FrontendURL + "/reset-password?token=" + token
		}
	}
	// Always return the same response to avoid account enumeration.
	writeData(w, http.StatusOK, data, nil)
}

func (a *API) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		a.fail(w, r, invalid("password", "INVALID", err.Error()))
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var id, userID string
		if err := tx.QueryRow(r.Context(), `
			SELECT id, user_id FROM password_reset_tokens
			WHERE token_hash=$1 AND used_at IS NULL AND expires_at > now()
			FOR UPDATE`, auth.HashToken(req.Token)).Scan(&id, &userID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE users SET password_hash=$2 WHERE id=$1`, userID, hash); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE password_reset_tokens SET used_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL`, userID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			ActorUserID: &userID, Action: "auth.password_reset", EntityType: "user", EntityID: &userID,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			writeError(w, r, http.StatusUnprocessableEntity, "INVALID_TOKEN", "This reset link is invalid or has expired.")
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "password_reset"}, nil)
}
