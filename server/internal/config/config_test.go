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
