package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/pquerna/otp/totp"
	"github.com/sewio/sewio/internal/audit"

	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/secrets"
)

// ValidationError is a field-level input error that HTTP handlers map to 422.
type ValidationError struct {
	Field   string
	Code    string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

func validation(field, code, message string) error {
	return &ValidationError{Field: field, Code: code, Message: message}
}

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrEmailExists        = errors.New("an account with this email already exists")
	ErrAccountDisabled    = errors.New("account is disabled")
	ErrUnauthenticated    = errors.New("not authenticated")
	ErrTenantRequired     = errors.New("select a workspace first")
	ErrTenantNotFound     = errors.New("workspace not found")
	ErrForbidden          = errors.New("you do not have permission to perform this action")
	ErrSignupDisabled     = errors.New("self-service signup is disabled")
	ErrInvitationInvalid  = errors.New("invitation is invalid or has expired")
	ErrMFARequired        = errors.New("multi-factor authentication code required")
	ErrInvalidMFACode     = errors.New("invalid multi-factor authentication code")
)

// Service owns authentication, memberships and tenant provisioning.
type Service struct {
	pool       *pgxpool.Pool
	sessionTTL time.Duration
	sealer     *secrets.Sealer
}

func NewService(pool *pgxpool.Pool, sessionTTL time.Duration, sealers ...*secrets.Sealer) *Service {
	var sealer *secrets.Sealer
	if len(sealers) > 0 {
		sealer = sealers[0]
	}
	return &Service{pool: pool, sessionTTL: sessionTTL, sealer: sealer}
}

type User struct {
	ID            string  `json:"id"`
	Email         string  `json:"email"`
	DisplayName   string  `json:"display_name"`
	Phone         *string `json:"phone,omitempty"`
	AvatarURL     *string `json:"avatar_url,omitempty"`
	EmailVerified bool    `json:"email_verified"`
	MFAEnabled    bool    `json:"mfa_enabled"`
}

type TenantSummary struct {
	ID                 string `json:"id"`
	Slug               string `json:"slug"`
	DisplayName        string `json:"display_name"`
	Status             string `json:"status"`
	Currency           string `json:"currency"`
	Timezone           string `json:"timezone"`
	Onboarded          bool   `json:"onboarded"`
	PlanCode           string `json:"plan_code,omitempty"`
	PlanName           string `json:"plan_name,omitempty"`
	SubscriptionStatus string `json:"subscription_status,omitempty"`
}

type MembershipView struct {
	TenantID   string   `json:"tenant_id"`
	TenantSlug string   `json:"tenant_slug"`
	TenantName string   `json:"tenant_name"`
	Status     string   `json:"status"`
	Roles      []string `json:"roles"`
}

type Principal struct {
	User                   User             `json:"user"`
	SessionID              string           `json:"-"`
	ExpiresAt              time.Time        `json:"expires_at"`
	ActiveTenant           *TenantSummary   `json:"active_tenant,omitempty"`
	Membership             *MembershipView  `json:"membership,omitempty"`
	Memberships            []MembershipView `json:"memberships"`
	Permissions            []string         `json:"permissions"`
	Features               map[string]bool  `json:"features,omitempty"`
	PlatformAdmin          bool             `json:"platform_admin"`
	ImpersonatedBy         *string          `json:"impersonated_by,omitempty"`
	ImpersonationReason    *string          `json:"impersonation_reason,omitempty"`
	ImpersonationExpiresAt *time.Time       `json:"impersonation_expires_at,omitempty"`
}

func (p *Principal) Impersonating() bool {
	return p.ImpersonatedBy != nil && p.ActiveTenant != nil
}

func (p *Principal) Can(permission string) bool {
	for _, perm := range p.Permissions {
		if perm == permission || perm == "*" {
			return true
		}
	}
	return false
}

type RegisterInput struct {
	Email        string
	Password     string
	DisplayName  string
	BusinessName string
}

type LoginInput struct {
	Email    string
	Password string
	MFA      string
}

// Register creates a user, their first tenant, the owner role and onboarding
// state in one transaction, then starts a session.
func (s *Service) Register(ctx context.Context, in RegisterInput, userAgent, ipHash string) (string, Principal, error) {
	email, err := normalizeAndValidateEmail(in.Email)
	if err != nil {
		return "", Principal{}, err
	}
	if err := auth.ValidatePassword(in.Password); err != nil {
		return "", Principal{}, validation("password", "INVALID", err.Error())
	}
	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		return "", Principal{}, validation("display_name", "REQUIRED", "Display name is required.")
	}
	if len(displayName) > 160 {
		return "", Principal{}, validation("display_name", "TOO_LONG", "Display name must be 160 characters or fewer.")
	}
	businessName := strings.TrimSpace(in.BusinessName)
	if businessName == "" {
		return "", Principal{}, validation("business_name", "REQUIRED", "Business name is required.")
	}
	if len(businessName) > 200 {
		return "", Principal{}, validation("business_name", "TOO_LONG", "Business name must be 200 characters or fewer.")
	}

	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return "", Principal{}, err
	}

	var userID, tenantID string
	err = database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE email = $1)`, email).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrEmailExists
		}

		err := tx.QueryRow(ctx, `
			INSERT INTO users (email, display_name, password_hash)
			VALUES ($1, $2, $3)
			RETURNING id`, email, displayName, hash).Scan(&userID)
		if err != nil {
			return err
		}

		tenantID, err = provisionTenant(ctx, tx, userID, businessName, email)
		if err != nil {
			return err
		}

		return audit.Record(ctx, tx, audit.Entry{
			TenantID:    &tenantID,
			ActorUserID: &userID,
			Action:      "auth.register",
			EntityType:  "user",
			EntityID:    &userID,
			IPHash:      ipHash,
			Metadata:    map[string]any{"channel": "password"},
		})
	})
	if err != nil {
		return "", Principal{}, err
	}

	return s.startSession(ctx, userID, &tenantID, userAgent, ipHash)
}

// Login verifies credentials and starts a session against the user's first
// active membership.
func (s *Service) Login(ctx context.Context, in LoginInput, userAgent, ipHash string) (string, Principal, error) {
	email := auth.NormalizeEmail(in.Email)

	var (
		userID      string
		password    *string
		status      string
		displayName string
		mfaSecret   *string
		mfaEnabled  bool
	)
	err := s.pool.QueryRow(ctx, `
		SELECT id, password_hash, status, display_name, mfa_secret, mfa_enabled
		FROM users WHERE email = $1`, email,
	).Scan(&userID, &password, &status, &displayName, &mfaSecret, &mfaEnabled)
	if errors.Is(err, pgx.ErrNoRows) {
		// Perform a dummy bcrypt comparison to keep timing broadly similar.
		_ = auth.CheckPassword("$2a$12$0000000000000000000000000000000000000000000000000000", in.Password)
		return "", Principal{}, ErrInvalidCredentials
	}
	if err != nil {
		return "", Principal{}, err
	}
	if status != "active" {
		return "", Principal{}, ErrAccountDisabled
	}
	if password == nil || !auth.CheckPassword(*password, in.Password) {
		return "", Principal{}, ErrInvalidCredentials
	}
	if mfaEnabled {
		if strings.TrimSpace(in.MFA) == "" {
			return "", Principal{}, ErrMFARequired
		}
		if mfaSecret != nil {
			plain, openErr := s.sealer.Open([]byte(*mfaSecret))
			if openErr != nil {
				return "", Principal{}, openErr
			}
			value := string(plain)
			mfaSecret = &value
		}
		if mfaSecret == nil || !totp.Validate(strings.TrimSpace(in.MFA), *mfaSecret) {
			return "", Principal{}, ErrInvalidMFACode
		}
	}

	var tenantID *string
	err = s.pool.QueryRow(ctx, `
		SELECT tenant_id FROM tenant_memberships
		WHERE user_id = $1 AND status = 'active'
		ORDER BY joined_at ASC LIMIT 1`, userID).Scan(&tenantID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", Principal{}, err
	}

	if err := database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE users SET last_login_at = now() WHERE id = $1`, userID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			TenantID:    tenantID,
			ActorUserID: &userID,
			Action:      "auth.login",
			EntityType:  "user",
			EntityID:    &userID,
			IPHash:      ipHash,
			Metadata:    map[string]any{"channel": "password"},
		})
	}); err != nil {
		return "", Principal{}, err
	}

	return s.startSession(ctx, userID, tenantID, userAgent, ipHash)
}

// LoginWithGoogle upserts the Google identity, links it to an existing account
// by verified email or provisions a new tenant, then starts a session.
func (s *Service) LoginWithGoogle(ctx context.Context, claims auth.GoogleClaims, businessName, userAgent, ipHash string) (string, Principal, error) {
	var userID, tenantID string

	err := database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT u.id FROM users u
			JOIN oauth_accounts oa ON oa.user_id = u.id
			WHERE oa.provider = 'google' AND oa.provider_subject = $1`, claims.Subject,
		).Scan(&userID)

		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, claims.Email).Scan(&userID)
			if errors.Is(err, pgx.ErrNoRows) {
				displayName := strings.TrimSpace(claims.Name)
				if displayName == "" {
					displayName = strings.Split(claims.Email, "@")[0]
				}
				var avatar *string
				if claims.Picture != "" {
					avatar = &claims.Picture
				}
				if err := tx.QueryRow(ctx, `
					INSERT INTO users (email, display_name, avatar_url, email_verified_at)
					VALUES ($1, $2, $3, now())
					RETURNING id`, claims.Email, displayName, avatar).Scan(&userID); err != nil {
					return err
				}

				name := strings.TrimSpace(businessName)
				if name == "" {
					name = displayName + " Workspace"
				}
				var err error
				tenantID, err = provisionTenant(ctx, tx, userID, name, claims.Email)
				if err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		} else if err != nil {
			return err
		}

		// Link the Google identity if this is the first Google sign-in.
		if _, err := tx.Exec(ctx, `
			INSERT INTO oauth_accounts (user_id, provider, provider_subject, email)
			VALUES ($1, 'google', $2, $3)
			ON CONFLICT (provider, provider_subject) DO NOTHING`,
			userID, claims.Subject, claims.Email,
		); err != nil {
			return err
		}

		// Existing users without a workspace get one so the product is usable.
		if tenantID == "" {
			err := tx.QueryRow(ctx, `
				SELECT tenant_id FROM tenant_memberships
				WHERE user_id = $1 AND status = 'active'
				ORDER BY joined_at ASC LIMIT 1`, userID).Scan(&tenantID)
			if errors.Is(err, pgx.ErrNoRows) {
				tenantID, err = provisionTenant(ctx, tx, userID, "My Workspace", claims.Email)
				if err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		}

		if _, err := tx.Exec(ctx, `UPDATE users SET last_login_at = now() WHERE id = $1`, userID); err != nil {
			return err
		}

		return audit.Record(ctx, tx, audit.Entry{
			TenantID:    &tenantID,
			ActorUserID: &userID,
			Action:      "auth.login",
			EntityType:  "user",
			EntityID:    &userID,
			IPHash:      ipHash,
			Metadata:    map[string]any{"channel": "google", "hosted_domain": claims.HostedDomain},
		})
	})
	if err != nil {
		return "", Principal{}, err
	}

	return s.startSession(ctx, userID, &tenantID, userAgent, ipHash)
}

func (s *Service) startSession(ctx context.Context, userID string, tenantID *string, userAgent, ipHash string) (string, Principal, error) {
	token, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		return "", Principal{}, err
	}
	var sessionID string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO sessions (user_id, token_hash, active_tenant_id, user_agent, ip_hash, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id`,
		userID, tokenHash, tenantID, truncate(userAgent, 500), ipHash, time.Now().Add(s.sessionTTL),
	).Scan(&sessionID)
	if err != nil {
		return "", Principal{}, err
	}

	principal, err := s.LoadPrincipal(ctx, sessionID)
	if err != nil {
		return "", Principal{}, err
	}
	return token, principal, nil
}

// Authenticate resolves a bearer/cookie token into a principal.
func (s *Service) Authenticate(ctx context.Context, token string) (Principal, error) {
	if strings.TrimSpace(token) == "" {
		return Principal{}, ErrUnauthenticated
	}
	var sessionID string
	err := s.pool.QueryRow(ctx, `
		SELECT id FROM sessions
		WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > now()`,
		auth.HashToken(token),
	).Scan(&sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, ErrUnauthenticated
	}
	if err != nil {
		return Principal{}, err
	}
	return s.LoadPrincipal(ctx, sessionID)
}

// LoadPrincipal loads the user, session, active tenant and computed
// permissions for a session ID.
func (s *Service) LoadPrincipal(ctx context.Context, sessionID string) (Principal, error) {
	var (
		p                      Principal
		userID                 string
		email                  string
		displayName            string
		phone                  *string
		avatar                 *string
		verifiedAt             *time.Time
		activeTenant           *string
		platformAdmin          bool
		impersonatedBy         *string
		impersonationReason    *string
		impersonationExpiresAt *time.Time
	)

	err := s.pool.QueryRow(ctx, `
		SELECT s.id, s.expires_at, u.id, u.email, u.display_name, u.phone, u.avatar_url,
		       u.email_verified_at, u.mfa_enabled, s.active_tenant_id,
		       EXISTS(SELECT 1 FROM platform_admins pa WHERE pa.user_id=u.id),
		       s.impersonated_by::text, s.impersonation_reason, s.impersonation_expires_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.id = $1 AND s.revoked_at IS NULL AND s.expires_at > now()`, sessionID,
	).Scan(&p.SessionID, &p.ExpiresAt, &userID, &email, &displayName, &phone, &avatar, &verifiedAt, &p.User.MFAEnabled, &activeTenant, &platformAdmin,
		&impersonatedBy, &impersonationReason, &impersonationExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, ErrUnauthenticated
	}
	if err != nil {
		return Principal{}, err
	}

	p.User = User{
		ID: userID, Email: email, DisplayName: displayName, Phone: phone,
		AvatarURL: avatar, EmailVerified: verifiedAt != nil,
	}
	p.PlatformAdmin = platformAdmin
	p.ImpersonatedBy = impersonatedBy
	p.ImpersonationReason = impersonationReason
	p.ImpersonationExpiresAt = impersonationExpiresAt
	if impersonationExpiresAt != nil && time.Now().After(*impersonationExpiresAt) {
		return Principal{}, ErrUnauthenticated
	}

	memberships, err := s.memberships(ctx, userID)
	if err != nil {
		return Principal{}, err
	}
	p.Memberships = memberships
	p.Permissions = []string{}

	if activeTenant != nil && impersonatedBy != nil {
		// Impersonation bypasses membership: a platform admin gets wildcard
		// permissions in the target workspace for the time-boxed session.
		tenant, err := s.tenantSummary(ctx, *activeTenant)
		if err != nil {
			if !errors.Is(err, ErrTenantNotFound) {
				return Principal{}, err
			}
		} else {
			p.ActiveTenant = &tenant
			p.Permissions = []string{"*"}
			if features, err := s.features(ctx, *activeTenant); err == nil {
				p.Features = features
			}
			// An impersonation session must not retain platform-admin powers.
			p.PlatformAdmin = false
		}
	} else if activeTenant != nil {
		tenant, membership, perms, err := s.tenantContext(ctx, *activeTenant, userID)
		if err != nil {
			if !errors.Is(err, ErrTenantNotFound) {
				return Principal{}, err
			}
		} else {
			p.ActiveTenant = tenant
			p.Membership = membership
			p.Permissions = perms
			if features, err := s.features(ctx, *activeTenant); err == nil {
				p.Features = features
			}
		}
	}

	_, _ = s.pool.Exec(ctx, `
		UPDATE sessions SET last_seen_at = now()
		WHERE id = $1 AND last_seen_at < now() - interval '5 minutes'`, sessionID)

	return p, nil
}

func (s *Service) memberships(ctx context.Context, userID string) ([]MembershipView, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT tm.tenant_id, t.slug, t.display_name, tm.status,
		       COALESCE(array_agg(r.name ORDER BY r.name) FILTER (WHERE r.name IS NOT NULL), '{}') AS roles
		FROM tenant_memberships tm
		JOIN tenants t ON t.id = tm.tenant_id
		LEFT JOIN membership_roles mr ON mr.membership_id = tm.id
		LEFT JOIN roles r ON r.id = mr.role_id
		WHERE tm.user_id = $1
		GROUP BY tm.tenant_id, t.slug, t.display_name, tm.status, tm.joined_at
		ORDER BY tm.joined_at ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []MembershipView
	for rows.Next() {
		var m MembershipView
		if err := rows.Scan(&m.TenantID, &m.TenantSlug, &m.TenantName, &m.Status, &m.Roles); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Service) tenantSummary(ctx context.Context, tenantID string) (TenantSummary, error) {
	var t TenantSummary
	var onboarded bool
	err := s.pool.QueryRow(ctx, `
		SELECT t.id, t.slug, t.display_name, t.status, t.default_currency, t.timezone,
		       COALESCE(op.status = 'completed', false),
		       COALESCE(sub.code, ''), COALESCE(sub.name, ''), COALESCE(sub.status, '')
		FROM tenants t
		LEFT JOIN onboarding_progress op ON op.tenant_id = t.id
		LEFT JOIN LATERAL (
			SELECT pl.code, pl.name, s.status
			FROM subscriptions s
			JOIN plans pl ON pl.id = s.plan_id
			WHERE s.tenant_id = t.id
			ORDER BY s.created_at DESC
			LIMIT 1
		) sub ON true
		WHERE t.id = $1 AND t.status NOT IN ('suspended','closed')`, tenantID,
	).Scan(&t.ID, &t.Slug, &t.DisplayName, &t.Status, &t.Currency, &t.Timezone, &onboarded,
		&t.PlanCode, &t.PlanName, &t.SubscriptionStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrTenantNotFound
	}
	if err != nil {
		return t, err
	}
	t.Onboarded = onboarded
	return t, nil
}

func (s *Service) tenantContext(ctx context.Context, tenantID, userID string) (*TenantSummary, *MembershipView, []string, error) {
	t, err := s.tenantSummary(ctx, tenantID)
	if err != nil {
		return nil, nil, nil, err
	}

	var m MembershipView
	err = s.pool.QueryRow(ctx, `
		SELECT tm.tenant_id, t.slug, t.display_name, tm.status,
		       COALESCE(array_agg(r.name ORDER BY r.name) FILTER (WHERE r.name IS NOT NULL), '{}')
		FROM tenant_memberships tm
		JOIN tenants t ON t.id = tm.tenant_id
		LEFT JOIN membership_roles mr ON mr.membership_id = tm.id
		LEFT JOIN roles r ON r.id = mr.role_id
		WHERE tm.tenant_id = $1 AND tm.user_id = $2 AND tm.status = 'active'
		GROUP BY tm.tenant_id, t.slug, t.display_name, tm.status`,
		tenantID, userID,
	).Scan(&m.TenantID, &m.TenantSlug, &m.TenantName, &m.Status, &m.Roles)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil, ErrTenantNotFound
	}
	if err != nil {
		return nil, nil, nil, err
	}

	perms, err := s.permissionsForMembership(ctx, tenantID, userID)
	if err != nil {
		return nil, nil, nil, err
	}
	return &t, &m, perms, nil
}

func (s *Service) permissionsForMembership(ctx context.Context, tenantID, userID string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT p.code
		FROM tenant_memberships tm
		JOIN membership_roles mr ON mr.membership_id = tm.id
		JOIN role_permissions rp ON rp.role_id = mr.role_id
		JOIN permissions p ON p.id = rp.permission_id
		WHERE tm.tenant_id = $1 AND tm.user_id = $2 AND tm.status = 'active'
		ORDER BY p.code`, tenantID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var perms []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		perms = append(perms, code)
	}
	return perms, rows.Err()
}

// features returns the latest subscription's plan module entitlements. A
// missing row is treated as enabled by the API gate, so this map only needs to
// carry explicit plan configuration.
func (s *Service) features(ctx context.Context, tenantID string) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT pe.feature_key, pe.enabled
		FROM plan_entitlements pe
		WHERE pe.plan_id = (
			SELECT plan_id FROM subscriptions
			WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 1
		)`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	features := map[string]bool{}
	for rows.Next() {
		var key string
		var enabled bool
		if err := rows.Scan(&key, &enabled); err != nil {
			return nil, err
		}
		features[key] = enabled
	}
	return features, rows.Err()
}

// SelectTenant validates membership and switches the session's active tenant.
func (s *Service) SelectTenant(ctx context.Context, p Principal, tenantID string) (Principal, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM tenant_memberships tm
			JOIN tenants t ON t.id = tm.tenant_id
			WHERE tm.tenant_id = $1 AND tm.user_id = $2
			  AND tm.status = 'active' AND t.status NOT IN ('suspended','closed'))`,
		tenantID, p.User.ID,
	).Scan(&exists)
	if err != nil {
		return Principal{}, err
	}
	if !exists {
		return Principal{}, ErrTenantNotFound
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE sessions SET active_tenant_id = $1 WHERE id = $2`, tenantID, p.SessionID); err != nil {
		return Principal{}, err
	}
	return s.LoadPrincipal(ctx, p.SessionID)
}

// RotateSession issues a fresh session token and revokes the old one. The new
// session inherits the user and active tenant.
func (s *Service) RotateSession(ctx context.Context, sessionID, userAgent, ipHash string) (string, Principal, error) {
	var userID string
	var tenantID *string
	var impersonatedBy *string
	var impersonationReason *string
	var impersonationExpiresAt *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT user_id, active_tenant_id, impersonated_by::text, impersonation_reason,
		       impersonation_expires_at
		FROM sessions
		WHERE id = $1 AND revoked_at IS NULL AND expires_at > now()`, sessionID,
	).Scan(&userID, &tenantID, &impersonatedBy, &impersonationReason, &impersonationExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", Principal{}, ErrUnauthenticated
	}
	if err != nil {
		return "", Principal{}, err
	}

	token, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		return "", Principal{}, err
	}
	expiresAt := time.Now().Add(s.sessionTTL)
	// Never extend an impersonation window through a token refresh.
	if impersonationExpiresAt != nil && impersonationExpiresAt.Before(expiresAt) {
		expiresAt = *impersonationExpiresAt
	}
	var newSessionID string
	err = database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO sessions (user_id, token_hash, active_tenant_id, user_agent, ip_hash, expires_at,
			                      impersonated_by, impersonation_reason, impersonation_expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING id`,
			userID, tokenHash, tenantID, truncate(userAgent, 500), ipHash, expiresAt,
			impersonatedBy, impersonationReason, impersonationExpiresAt,
		).Scan(&newSessionID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE sessions SET revoked_at = now() WHERE id = $1`, sessionID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			TenantID:    tenantID,
			ActorUserID: &userID,
			Action:      "auth.session.refresh",
			EntityType:  "session",
			EntityID:    &newSessionID,
			IPHash:      ipHash,
		})
	})
	if err != nil {
		return "", Principal{}, err
	}

	principal, err := s.LoadPrincipal(ctx, newSessionID)
	if err != nil {
		return "", Principal{}, err
	}
	return token, principal, nil
}

// AcceptInvitation consumes a pending invitation, creates or reuses the user,
// assigns the invited roles and starts a session.
func (s *Service) AcceptInvitation(ctx context.Context, token, password, displayName, userAgent, ipHash string) (string, Principal, error) {
	if strings.TrimSpace(token) == "" {
		return "", Principal{}, ErrInvitationInvalid
	}
	var (
		invitationID, tenantID, email, status string
		roleIDsRaw                            []byte
		expiresAt                             time.Time
	)
	err := s.pool.QueryRow(ctx, `
		SELECT id, tenant_id, email, role_ids, status, expires_at
		FROM invitations WHERE token_hash=$1`, auth.HashToken(token)).
		Scan(&invitationID, &tenantID, &email, &roleIDsRaw, &status, &expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", Principal{}, ErrInvitationInvalid
	}
	if err != nil {
		return "", Principal{}, err
	}
	if status != "pending" || time.Now().After(expiresAt) {
		return "", Principal{}, ErrInvitationInvalid
	}
	var roleIDs []string
	if err := json.Unmarshal(roleIDsRaw, &roleIDs); err != nil {
		return "", Principal{}, err
	}

	var userID string
	err = s.pool.QueryRow(ctx, `SELECT id FROM users WHERE email=$1`, email).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := auth.ValidatePassword(password); err != nil {
			return "", Principal{}, validation("password", "INVALID", err.Error())
		}
		hash, err := auth.HashPassword(password)
		if err != nil {
			return "", Principal{}, err
		}
		name := strings.TrimSpace(displayName)
		if name == "" {
			name = strings.Split(email, "@")[0]
		}
		err = s.pool.QueryRow(ctx, `
			INSERT INTO users (email, display_name, password_hash, email_verified_at)
			VALUES ($1,$2,$3,now()) RETURNING id`, email, name, hash).Scan(&userID)
		if err != nil {
			return "", Principal{}, err
		}
	} else if err != nil {
		return "", Principal{}, err
	}

	err = database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var membershipID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO tenant_memberships (tenant_id, user_id, status)
			VALUES ($1,$2,'active')
			ON CONFLICT (tenant_id, user_id) DO UPDATE SET status='active'
			RETURNING id`, tenantID, userID).Scan(&membershipID); err != nil {
			return err
		}
		for _, roleID := range roleIDs {
			if _, err := tx.Exec(ctx, `
				INSERT INTO membership_roles (membership_id, role_id) VALUES ($1,$2)
				ON CONFLICT DO NOTHING`, membershipID, roleID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE invitations SET status='accepted', accepted_at=now() WHERE id=$1`, invitationID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &userID,
			Action: "invitation.accepted", EntityType: "invitation", EntityID: &invitationID,
			IPHash: ipHash, CorrelationID: "",
		})
	})
	if err != nil {
		return "", Principal{}, err
	}
	return s.startSession(ctx, userID, &tenantID, userAgent, ipHash)
}

// Logout revokes the session.
func (s *Service) Logout(ctx context.Context, sessionID string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE sessions SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, sessionID)
	return err
}

// RequirePermission returns ErrForbidden when the principal lacks a permission.
func RequirePermission(p Principal, permission string) error {
	if !p.Can(permission) {
		return ErrForbidden
	}
	return nil
}

// ---------------------------------------------------------------------------
// Tenant provisioning
// ---------------------------------------------------------------------------

func provisionTenant(ctx context.Context, tx pgx.Tx, userID, businessName, email string) (string, error) {
	slug, err := uniqueSlug(ctx, tx, slugify(businessName))
	if err != nil {
		return "", err
	}
	display := strings.TrimSpace(businessName)

	var tenantID string
	err = tx.QueryRow(ctx, `
		INSERT INTO tenants (slug, legal_name, display_name, status, settings)
		VALUES ($1, $2, $3, 'pending_setup', '{}'::jsonb)
		RETURNING id`, slug, businessName, display).Scan(&tenantID)
	if err != nil {
		return "", err
	}

	var membershipID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO tenant_memberships (tenant_id, user_id, status)
		VALUES ($1, $2, 'active') RETURNING id`, tenantID, userID).Scan(&membershipID); err != nil {
		return "", err
	}

	if err := seedRoles(ctx, tx, tenantID, membershipID); err != nil {
		return "", err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO tenant_business_profiles (tenant_id, business_name, email)
		VALUES ($1, $2, $3)`, tenantID, businessName, email); err != nil {
		return "", err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO onboarding_progress (tenant_id, status, steps)
		VALUES ($1, 'in_progress', '{"business_profile": true}'::jsonb)`, tenantID); err != nil {
		return "", err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO tenant_settings (tenant_id, key, value)
		VALUES ($1, 'production_entry', '{"mode":"grid","requires_approval":false}'::jsonb)`,
		tenantID); err != nil {
		return "", err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO units_of_measure (tenant_id, code, name, dimension, precision) VALUES
			($1,'PCS','Pieces','count',0), ($1,'KG','Kilograms','weight',3),
			($1,'MTR','Metres','length',2), ($1,'LTR','Litres','volume',3),
			($1,'BOX','Boxes','count',0), ($1,'HRS','Hours','time',2)
		ON CONFLICT (tenant_id, code) DO NOTHING`, tenantID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO product_categories (tenant_id, code, name) VALUES
			($1,'APPAREL','Apparel'), ($1,'SERVICE','Services')
		ON CONFLICT (tenant_id, code) DO NOTHING`, tenantID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO material_categories (tenant_id, code, name) VALUES
			($1,'YARN','Yarn'), ($1,'FABRIC','Fabric'),
			($1,'PACKAGING','Packaging'), ($1,'CONSUMABLE','Consumables')
		ON CONFLICT (tenant_id, code) DO NOTHING`, tenantID); err != nil {
		return "", err
	}
	// Signup defaults are controlled from the platform console. Fall back to the
	// Starter plan and 14 days if the settings row is unavailable.
	defaultPlanCode, trialDays := "starter", 14
	if err := tx.QueryRow(ctx, `
		SELECT default_plan_code, trial_days FROM platform_signup_defaults WHERE singleton`).
		Scan(&defaultPlanCode, &trialDays); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if trialDays < 1 || trialDays > 365 {
		trialDays = 14
	}

	var planID string
	err = tx.QueryRow(ctx, `SELECT id FROM plans WHERE code=$1 AND status='active'`, defaultPlanCode).Scan(&planID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id FROM plans WHERE code='starter' AND status='active'`).Scan(&planID)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id FROM plans WHERE status='active' ORDER BY price LIMIT 1`).Scan(&planID)
	}
	if err != nil {
		return "", err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO subscriptions (tenant_id, plan_id, status, trial_start, trial_end, period_start, period_end)
		SELECT $1, $2, 'trial', now(), now() + make_interval(days => $3),
		       now(), now() + make_interval(days => $3)
		WHERE NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.tenant_id=$1)`, tenantID, planID, trialDays); err != nil {
		return "", err
	}

	return tenantID, nil
}

type roleTemplate struct {
	Code        string
	Name        string
	Description string
	Permissions []string
}

var roleTemplates = []roleTemplate{
	{"owner", "Owner", "Full access to the workspace, settings, users and finances", []string{"*"}},
	{"manager", "Manager", "Operational management across business modules", []string{
		"customers.*", "suppliers.*", "products.*", "materials.*", "orders.*", "quotations.*",
		"production.*", "inventory.*", "procurement.*", "workforce.*", "machines.*",
		"quality.*", "dispatch.*", "billing.*", "expenses.*", "calendar.*",
		"reports.*", "dashboard.view", "notifications.*", "settings.notifications", "audit.view", "settings.view",
		"onboarding.view", "documents.*", "data.*",
	}},
	{"sales", "Sales", "Customers, quotations and sales orders", []string{
		"customers.*", "orders.*", "quotations.*", "calendar.*", "products.view",
		"materials.view", "reports.view", "reports.export", "dashboard.view",
		"notifications.*", "onboarding.view", "documents.*", "data.export",
	}},
	{"accountant", "Accountant", "Billing, receipts, expenses and receivables", []string{
		"billing.*", "expenses.*", "customers.view", "orders.view", "reports.*",
		"dashboard.view", "audit.view", "notifications.*", "settings.view", "documents.*", "data.*",
	}},
	{"storekeeper", "Storekeeper", "Materials, stock and goods receipts", []string{
		"inventory.*", "procurement.*", "materials.*", "products.view", "suppliers.view",
		"reports.view", "dashboard.view", "notifications.*", "documents.*", "data.import",
	}},
	{"production", "Production", "Work orders, routing, stages and resources", []string{
		"production.*", "orders.view", "products.view", "materials.view", "inventory.view",
		"workforce.*", "machines.*", "quality.*", "calendar.*", "reports.view",
		"dashboard.view", "notifications.*",
	}},
	{"quality", "Quality Inspector", "Inspections, defects and rework", []string{
		"quality.*", "production.view", "orders.view", "products.view", "reports.view",
		"dashboard.view", "notifications.*",
	}},
	{"dispatch", "Dispatch", "Packing, delivery and dispatch", []string{
		"dispatch.*", "orders.view", "inventory.view", "products.view", "reports.view",
		"dashboard.view", "notifications.*",
	}},
	{"worker", "Worker / Operator", "Assigned work and production reporting", []string{
		"production.view", "production.create", "production.edit",
		"dashboard.view", "notifications.view",
	}},
}

func seedRoles(ctx context.Context, tx pgx.Tx, tenantID, ownerMembershipID string) error {
	rows, err := tx.Query(ctx, `SELECT code, id FROM permissions`)
	if err != nil {
		return err
	}
	permissions := map[string]string{}
	for rows.Next() {
		var code, id string
		if err := rows.Scan(&code, &id); err != nil {
			rows.Close()
			return err
		}
		permissions[code] = id
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	roleIDs := make(map[string]string, len(roleTemplates))
	for _, tpl := range roleTemplates {
		var roleID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO roles (tenant_id, code, name, description, is_system)
			VALUES ($1, $2, $3, $4, true)
			RETURNING id`, tenantID, tpl.Code, tpl.Name, tpl.Description).Scan(&roleID); err != nil {
			return err
		}
		roleIDs[tpl.Code] = roleID
	}

	// Associate permissions in one COPY instead of issuing a network round
	// trip for every role-permission pair. Provisioning runs against a remote
	// database in production, where the per-row round trips made signup exceed
	// the proxy timeout.
	rolePermissionRows := make([][]any, 0)
	for _, tpl := range roleTemplates {
		roleID := roleIDs[tpl.Code]
		for code, id := range permissions {
			if matches(tpl.Permissions, code) {
				rolePermissionRows = append(rolePermissionRows, []any{roleID, id})
			}
		}
	}
	if len(rolePermissionRows) > 0 {
		if _, err := tx.CopyFrom(ctx, []string{"role_permissions"}, []string{"role_id", "permission_id"}, pgx.CopyFromRows(rolePermissionRows)); err != nil {
			return err
		}
	}
	if ownerRoleID, ok := roleIDs["owner"]; ok {
		if _, err := tx.Exec(ctx,
			`INSERT INTO membership_roles (membership_id, role_id) VALUES ($1, $2)`,
			ownerMembershipID, ownerRoleID); err != nil {
			return err
		}
	}
	return nil
}

func matches(patterns []string, code string) bool {
	for _, p := range patterns {
		if p == "*" || p == code {
			return true
		}
		if strings.HasSuffix(p, ".*") && strings.HasPrefix(code, strings.TrimSuffix(p, "*")) {
			return true
		}
	}
	return false
}

func uniqueSlug(ctx context.Context, tx pgx.Tx, base string) (string, error) {
	if base == "" {
		base = "workspace"
	}
	for i := 0; i < 20; i++ {
		candidate := base
		if i > 0 {
			candidate = fmt.Sprintf("%s-%d", base, i+1)
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tenants WHERE slug = $1)`, candidate).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
	suffix, err := auth.RandomToken(3)
	if err != nil {
		return "", err
	}
	return base + "-" + strings.ToLower(suffix), nil
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonSlug.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 60 {
		s = strings.Trim(s[:60], "-")
	}
	if s == "" {
		return "workspace"
	}
	return s
}

func normalizeAndValidateEmail(raw string) (string, error) {
	email := auth.NormalizeEmail(raw)
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(email) > 254 {
		return "", validation("email", "INVALID_FORMAT", "Enter a valid email address.")
	}
	return email, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// IsUniqueViolation reports a PostgreSQL unique constraint error.
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// StartImpersonation opens a time-boxed session for a platform admin in a
// target tenant. The new session carries an explicit marker so every audit
// row and the /auth/me payload show who is really acting.
func (s *Service) StartImpersonation(ctx context.Context, p Principal, tenantID, reason string, minutes int, userAgent, ipHash string) (string, Principal, error) {
	if !p.PlatformAdmin {
		return "", Principal{}, ErrUnauthenticated
	}
	if p.ImpersonatedBy != nil {
		return "", Principal{}, validation("impersonation", "ALREADY_IMPERSONATING", "End the current impersonation before starting another.")
	}
	reason = strings.TrimSpace(reason)
	if len(reason) < 5 {
		return "", Principal{}, validation("reason", "TOO_SHORT", "Give a reason of at least 5 characters.")
	}
	if minutes <= 0 {
		minutes = 30
	}
	if minutes > 60 {
		minutes = 60
	}
	if _, err := s.tenantSummary(ctx, tenantID); err != nil {
		return "", Principal{}, err
	}
	token, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		return "", Principal{}, err
	}
	expiresAt := time.Now().Add(time.Duration(minutes) * time.Minute)
	var sessionID string
	err = database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO sessions (user_id, token_hash, active_tenant_id, user_agent, ip_hash, expires_at,
			                      impersonated_by, impersonation_reason, impersonation_expires_at)
			VALUES ($1,$2,$3,$4,$5,$6,$1,$7,$6)
			RETURNING id`,
			p.User.ID, tokenHash, tenantID, truncate(userAgent, 500), ipHash, expiresAt, reason,
		).Scan(&sessionID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "platform.impersonation.started", EntityType: "session", EntityID: &sessionID,
			Reason: reason, IPHash: ipHash,
			Metadata: map[string]any{"minutes": minutes, "expires_at": expiresAt},
		})
	})
	if err != nil {
		return "", Principal{}, err
	}
	principal, err := s.LoadPrincipal(ctx, sessionID)
	if err != nil {
		return "", Principal{}, err
	}
	return token, principal, nil
}

// EndImpersonation revokes the current impersonation session and records it.
func (s *Service) EndImpersonation(ctx context.Context, p Principal) error {
	if p.ImpersonatedBy == nil {
		return validation("impersonation", "NOT_IMPERSONATING", "This session is not impersonating a workspace.")
	}
	tenantID := ""
	if p.ActiveTenant != nil {
		tenantID = p.ActiveTenant.ID
	}
	var tenantPtr *string
	if tenantID != "" {
		tenantPtr = &tenantID
	}
	return database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at=now() WHERE id=$1`, p.SessionID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			TenantID: tenantPtr, ActorUserID: &p.User.ID,
			Action: "platform.impersonation.ended", EntityType: "session", EntityID: &p.SessionID,
		})
	})
}
