package config

import "testing"

func clearEmailEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	t.Setenv("MAILJET_API_KEY", "")
	t.Setenv("MAILJET_API_SECRET", "")
	t.Setenv("MAILJET_FROM_EMAIL", "")
	t.Setenv("SMTP_HOST", "")
	t.Setenv("SMTP_FROM", "")
}

func TestMailjetPlaceholderValuesAreNotConfigured(t *testing.T) {
	clearEmailEnv(t)
	t.Setenv("MAILJET_API_KEY", "your-api-key")
	t.Setenv("MAILJET_API_SECRET", "your-api-secret")
	t.Setenv("MAILJET_FROM_EMAIL", "no-reply@your-verified-domain.com")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.MailjetEnabled() {
		t.Fatal("mailjet should be disabled for placeholder credentials")
	}
	if cfg.EmailEnabled() {
		t.Fatal("email should be disabled for placeholder credentials")
	}
}

func TestMailjetRealValuesEnableEmail(t *testing.T) {
	clearEmailEnv(t)
	t.Setenv("MAILJET_API_KEY", "key")
	t.Setenv("MAILJET_API_SECRET", "secret")
	t.Setenv("MAILJET_FROM_EMAIL", "no-reply@example.com")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.MailjetEnabled() || !cfg.EmailEnabled() {
		t.Fatal("mailjet should be enabled with real credentials")
	}
}

func TestPartialMailjetDoesNotEnableEmail(t *testing.T) {
	clearEmailEnv(t)
	t.Setenv("MAILJET_API_KEY", "key")
	t.Setenv("MAILJET_FROM_EMAIL", "no-reply@example.com")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.MailjetEnabled() || cfg.EmailEnabled() {
		t.Fatal("email should stay disabled when the secret is missing")
	}
}

func TestSMTPEnablesEmail(t *testing.T) {
	clearEmailEnv(t)
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_FROM", "no-reply@example.com")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.MailjetEnabled() {
		t.Fatal("mailjet should be disabled")
	}
	if !cfg.EmailEnabled() {
		t.Fatal("smtp configuration should enable email")
	}
}

func TestProductionRejectsInsecureCookies(t *testing.T) {
	clearEmailEnv(t)
	t.Setenv("APP_ENV", "production")
	t.Setenv("COOKIE_SECURE", "false")

	if _, err := Load(); err == nil {
		t.Fatal("production config must reject insecure session cookies")
	}
}

func TestLoadRejectsInvalidTrustedProxyCIDR(t *testing.T) {
	clearEmailEnv(t)
	t.Setenv("TRUSTED_PROXY_CIDRS", "not-a-cidr")

	if _, err := Load(); err == nil {
		t.Fatal("invalid trusted proxy CIDR should be rejected")
	}
}
