package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/observability"
)

type ctxKey string

const (
	correlationKey ctxKey = "correlation_id"
	traceKey       ctxKey = "trace_id"
)

type fieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type errorEnvelope struct {
	Error struct {
		Code          string       `json:"code"`
		Message       string       `json:"message"`
		Details       []fieldError `json:"details,omitempty"`
		CorrelationID string       `json:"correlation_id,omitempty"`
	} `json:"error"`
}

type envelope struct {
	Data any            `json:"data"`
	Meta map[string]any `json:"meta,omitempty"`
}

func correlationID(ctx context.Context) string {
	if v, ok := ctx.Value(correlationKey).(string); ok && v != "" {
		return v
	}
	return observability.CorrelationID(ctx)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Error("write json response", "error", err)
	}
}

func writeData(w http.ResponseWriter, status int, data any, meta map[string]any) {
	writeJSON(w, status, envelope{Data: data, Meta: meta})
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string, details ...fieldError) {
	var env errorEnvelope
	env.Error.Code = code
	env.Error.Message = message
	env.Error.Details = details
	env.Error.CorrelationID = correlationID(r.Context())
	writeJSON(w, status, env)
}

// fail maps domain errors onto the documented error envelope.
func (a *API) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, identity.ErrInvalidCredentials):
		writeError(w, r, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Email or password is incorrect.")
	case errors.Is(err, identity.ErrUnauthenticated):
		writeError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "Sign in to continue.")
	case errors.Is(err, identity.ErrMFARequired):
		writeError(w, r, http.StatusUnauthorized, "MFA_REQUIRED", "Enter your authenticator code to continue.")
	case errors.Is(err, identity.ErrInvalidMFACode):
		writeError(w, r, http.StatusUnauthorized, "INVALID_MFA_CODE", "The authenticator code is invalid.")
	case errors.Is(err, identity.ErrAccountDisabled):
		writeError(w, r, http.StatusForbidden, "ACCOUNT_DISABLED", "This account is disabled.")
	case errors.Is(err, identity.ErrEmailExists):
		writeError(w, r, http.StatusConflict, "EMAIL_EXISTS", "An account with this email already exists.")
	case errors.Is(err, identity.ErrTenantRequired):
		writeError(w, r, http.StatusConflict, "TENANT_REQUIRED", "Select a workspace before continuing.")
	case errors.Is(err, identity.ErrTenantNotFound):
		writeError(w, r, http.StatusNotFound, "TENANT_NOT_FOUND", "Workspace not found.")
	case errors.Is(err, identity.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
	case errors.Is(err, identity.ErrSignupDisabled):
		writeError(w, r, http.StatusForbidden, "SIGNUP_DISABLED", "Self-service signup is disabled.")
	default:
		var ve *validationError
		if errors.As(err, &ve) {
			writeError(w, r, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "Request could not be processed.", ve.Fields...)
			return
		}
		var ive *identity.ValidationError
		if errors.As(err, &ive) {
			writeError(w, r, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "Request could not be processed.",
				fieldError{Field: ive.Field, Code: ive.Code, Message: ive.Message})
			return
		}
		if errors.Is(err, errNotFound) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "Resource not found.")
			return
		}
		if errors.Is(err, errVersionConflict) {
			writeError(w, r, http.StatusConflict, "VERSION_CONFLICT", "This record was changed by someone else. Reload and try again.")
			return
		}
		slog.ErrorContext(r.Context(), "request failed", "error", err, "correlation_id", correlationID(r.Context()))
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected error occurred.")
	}
}

var errNotFound = errors.New("not found")
var errVersionConflict = errors.New("version conflict")

type validationError struct {
	Fields []fieldError
}

func (v *validationError) Error() string { return "validation failed" }

func invalid(field, code, message string) error {
	return &validationError{Fields: []fieldError{{Field: field, Code: code, Message: message}}}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return invalid("body", "INVALID_JSON", "Request body is not valid JSON.")
	}
	// Reject trailing JSON documents.
	if dec.More() {
		return invalid("body", "INVALID_JSON", "Request body must contain a single JSON object.")
	}
	return nil
}
