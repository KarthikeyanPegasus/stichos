package config

import (
	"errors"
	"fmt"
	"net"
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
	StorefrontURL            string
	AllowedOrigin            []string
	TrustedProxyCIDRs        []string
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
	MailjetAPIKey            string
	MailjetAPISecret         string
	MailjetFromEmail         string
	MailjetFromName          string
	MailjetSandbox           bool
	MailjetEndpoint          string
	SMSWebhookURL            string
	SMSToken                 string
	WhatsAppWebhookURL       string
	WhatsAppToken            string
	PlatformAdminEmails      []string
	PlatformGSTStateCode     string
	AlertWebhookURL          string
	AlertWebhookSecret       string
	MetricsToken             string
	RazorpayKeyID            string
	RazorpayKeySecret        string
	CRMEmailWebhookSecret    string
	CRMEmailWebhookUser      string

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

	mailjetSandbox := false
	if raw := os.Getenv("MAILJET_SANDBOX_MODE"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("invalid MAILJET_SANDBOX_MODE: %w", err)
		}
		mailjetSandbox = v
	}

	secure := env == "production"
	if raw := os.Getenv("COOKIE_SECURE"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("invalid COOKIE_SECURE: %w", err)
		}
		secure = v
	}
	if env == "production" && !secure {
		return Config{}, errors.New("COOKIE_SECURE cannot be disabled in production")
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

	trustedProxyCIDRs := splitList(os.Getenv("TRUSTED_PROXY_CIDRS"))
	for _, cidr := range trustedProxyCIDRs {
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			return Config{}, fmt.Errorf("invalid TRUSTED_PROXY_CIDRS entry %q: %w", cidr, err)
		}
	}

	exposeDevTokens := env != "production"
	if raw := os.Getenv("EXPOSE_DEV_TOKENS"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("invalid EXPOSE_DEV_TOKENS: %w", err)
		}
		if env != "production" {
			exposeDevTokens = v
		}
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
		StorefrontURL:            strings.TrimRight(getenv("STOREFRONT_URL", "http://order-sewio.localhost:5173"), "/"),
		AllowedOrigin:            origins,
		TrustedProxyCIDRs:        trustedProxyCIDRs,
		SessionTTL:               sessionTTL,
		CookieSecure:             secure,
		CookieDomain:             strings.TrimSpace(os.Getenv("COOKIE_DOMAIN")),
		AllowSignup:              allowSignup,
		UploadDir:                getenv("UPLOAD_DIR", "./uploads"),
		ExposeDevTokens:          exposeDevTokens,
		MalwareScanCommand:       strings.TrimSpace(os.Getenv("MALWARE_SCAN_COMMAND")),
		IntegrationEncryptionKey: integrationKey,
		SMTPHost:                 strings.TrimSpace(os.Getenv("SMTP_HOST")),
		SMTPPort:                 getenv("SMTP_PORT", "587"),
		SMTPUser:                 os.Getenv("SMTP_USER"),
		SMTPPass:                 os.Getenv("SMTP_PASS"),
		SMTPFrom:                 strings.TrimSpace(os.Getenv("SMTP_FROM")),
		MailjetAPIKey:            envSetting("MAILJET_API_KEY", "your-api-key"),
		MailjetAPISecret:         envSetting("MAILJET_API_SECRET", "your-api-secret"),
		MailjetFromEmail:         envSetting("MAILJET_FROM_EMAIL", "no-reply@your-verified-domain.com"),
		MailjetFromName:          strings.TrimSpace(os.Getenv("MAILJET_FROM_NAME")),
		MailjetSandbox:           mailjetSandbox,
		MailjetEndpoint:          getenv("MAILJET_API_URL", "https://api.mailjet.com/v3.1/send"),
		SMSWebhookURL:            strings.TrimSpace(os.Getenv("SMS_WEBHOOK_URL")),
		SMSToken:                 os.Getenv("SMS_TOKEN"),
		WhatsAppWebhookURL:       strings.TrimSpace(os.Getenv("WHATSAPP_WEBHOOK_URL")),
		WhatsAppToken:            os.Getenv("WHATSAPP_TOKEN"),
		PlatformAdminEmails:      splitList(os.Getenv("PLATFORM_ADMIN_EMAILS")),
		PlatformGSTStateCode:     getenv("PLATFORM_GST_STATE_CODE", "33"),
		AlertWebhookURL:          os.Getenv("ALERT_WEBHOOK_URL"),
		AlertWebhookSecret:       os.Getenv("ALERT_WEBHOOK_SECRET"),
		MetricsToken:             strings.TrimSpace(os.Getenv("METRICS_TOKEN")),
		RazorpayKeyID:            strings.TrimSpace(os.Getenv("RAZORPAY_KEY_ID")),
		RazorpayKeySecret:        strings.TrimSpace(os.Getenv("RAZORPAY_KEY_SECRET")),
		CRMEmailWebhookSecret:    strings.TrimSpace(os.Getenv("CRM_EMAIL_WEBHOOK_SECRET")),
		CRMEmailWebhookUser:      strings.TrimSpace(os.Getenv("CRM_EMAIL_WEBHOOK_USER")),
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

// MailjetEnabled reports whether the Mailjet Email API is configured.
func (c Config) MailjetEnabled() bool {
	return c.MailjetAPIKey != "" && c.MailjetAPISecret != "" && c.MailjetFromEmail != ""
}

// EmailEnabled reports whether any outbound email provider is configured.
// When this is false, email delivery workers are not started and no email is
// sent (queued notifications remain in place).
func (c Config) EmailEnabled() bool {
	return c.MailjetEnabled() || (c.SMTPHost != "" && c.SMTPFrom != "")
}

// envSetting reads an env var and trims it, treating the documented template
// placeholder value as unset so copying .env.example does not enable a provider
// with fake credentials.
func envSetting(key, placeholder string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if placeholder != "" && strings.EqualFold(v, placeholder) {
		return ""
	}
	return v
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
