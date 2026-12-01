package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/sewio/sewio/internal/secrets"
)

// Config is the runtime configuration for the API server, loaded from
// environment variables. Secrets are never logged.
type Config struct {
	Environment              string
	Port                     string
	DatabaseURL              string
	RedisURL                 string
	CacheTTL                 time.Duration
	FrontendURL              string
	AllowedOrigin            []string
	SessionTTL               time.Duration
	CookieSecure             bool
	CookieDomain             string
	AllowSignup              bool
	UploadDir                string
	ExposeDevTokens          bool
	MalwareScanCommand       string
	IntegrationEncryptionKey string
	SMTPHost                 string
	SMTPPort                 string
	SMTPUser                 string
	SMTPPass                 string
	SMTPFrom                 string
	SMSWebhookURL            string
	SMSToken                 string
	WhatsAppWebhookURL       string
	WhatsAppToken            string
	PlatformAdminEmails      []string

	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string
	GoogleIssuer       string
	GoogleJWKSURL      string
	GoogleTokenURL     string
	GoogleAuthURL      string

	// Optional for local development only. Never enable in production.
	DevLogin bool
}

func Load() (Config, error) {
	env := getenv("APP_ENV", "development")
	frontend := getenv("FRONTEND_URL", "http://localhost:5173")
	origins := []string{frontend}
	for _, o := range strings.Split(getenv("CORS_ALLOWED_ORIGINS", ""), ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins = append(origins, o)
		}
	}

	sessionTTL := 7 * 24 * time.Hour
	if raw := os.Getenv("SESSION_TTL"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return Config{}, fmt.Errorf("invalid SESSION_TTL: %w", err)
		}
		sessionTTL = d
	}

	allowSignup := true
	if raw := os.Getenv("ALLOW_SIGNUP"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("invalid ALLOW_SIGNUP: %w", err)
		}
		allowSignup = v
	}

	secure := env == "production"
	if raw := os.Getenv("COOKIE_SECURE"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("invalid COOKIE_SECURE: %w", err)
		}
		secure = v
	}

	devLogin := false
	if raw := os.Getenv("DEV_LOGIN"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("invalid DEV_LOGIN: %w", err)
		}
		devLogin = v
	}
	if devLogin && env == "production" {
		return Config{}, fmt.Errorf("DEV_LOGIN is not allowed in production")
	}

	integrationKey := strings.TrimSpace(os.Getenv("INTEGRATION_ENCRYPTION_KEY"))
	if integrationKey != "" {
		if _, err := secrets.ParseKey(integrationKey); err != nil {
			return Config{}, fmt.Errorf("invalid INTEGRATION_ENCRYPTION_KEY: %w", err)
		}
	}
	if env == "production" && integrationKey == "" {
		return Config{}, errors.New("INTEGRATION_ENCRYPTION_KEY is required in production")
	}

	cacheTTL := 20 * time.Second
	if raw := os.Getenv("CACHE_TTL_SECONDS"); raw != "" {
		seconds, err := strconv.Atoi(raw)
		if err != nil || seconds < 0 || seconds > 3600 {
			return Config{}, fmt.Errorf("invalid CACHE_TTL_SECONDS")
		}
		cacheTTL = time.Duration(seconds) * time.Second
	}

	cfg := Config{
		Environment:              env,
		Port:                     getenv("PORT", "8080"),
		DatabaseURL:              getenv("DATABASE_URL", "postgres://localhost:5432/stitchos?sslmode=disable"),
		RedisURL:                 os.Getenv("REDIS_URL"),
		CacheTTL:                 cacheTTL,
		FrontendURL:              strings.TrimRight(frontend, "/"),
		AllowedOrigin:            origins,
		SessionTTL:               sessionTTL,
		CookieSecure:             secure,
		CookieDomain:             strings.TrimSpace(os.Getenv("COOKIE_DOMAIN")),
		AllowSignup:              allowSignup,
		UploadDir:                getenv("UPLOAD_DIR", "./uploads"),
		ExposeDevTokens:          env != "production",
		IntegrationEncryptionKey: integrationKey,
		PlatformAdminEmails:      splitList(os.Getenv("PLATFORM_ADMIN_EMAILS")),
		GoogleClientID:           os.Getenv("GOOGLE_CLIENT_ID"),
		GoogleClientSecret:       os.Getenv("GOOGLE_CLIENT_SECRET"),
		GoogleRedirectURL:        getenv("GOOGLE_REDIRECT_URL", "http://localhost:8080/api/v1/auth/google/callback"),
		GoogleIssuer:             getenv("GOOGLE_ISSUER", "https://accounts.google.com"),
		GoogleJWKSURL:            getenv("GOOGLE_JWKS_URL", "https://www.googleapis.com/oauth2/v3/certs"),
		GoogleTokenURL:           getenv("GOOGLE_TOKEN_URL", "https://oauth2.googleapis.com/token"),
		GoogleAuthURL:            getenv("GOOGLE_AUTH_URL", "https://accounts.google.com/o/oauth2/v2/auth"),
		DevLogin:                 devLogin,
	}
	return cfg, nil
}

// GoogleEnabled reports whether Google SSO is configured.
func (c Config) GoogleEnabled() bool {
	return c.GoogleClientID != "" && c.GoogleClientSecret != ""
}

func splitList(raw string) []string {
	var out []string
	for _, item := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(item); v != "" {
			out = append(out, strings.ToLower(v))
		}
	}
	return out
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
