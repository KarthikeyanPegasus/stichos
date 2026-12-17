package notify

import (
	"testing"

	"github.com/sewio/sewio/internal/config"
)

func TestEmailSenderFromConfigPrefersSMTP(t *testing.T) {
	cfg := config.Config{
		SMTPHost: "smtp.example.test", SMTPPort: "587", SMTPUser: "user", SMTPPass: "pass", SMTPFrom: "sales@example.test",
		MailjetAPIKey: "key", MailjetAPISecret: "secret", MailjetFromEmail: "mailjet@example.test", MailjetFromName: "Sewio",
	}
	smtp, ok := EmailSenderFromConfig(cfg).(*EmailSMTP)
	if !ok {
		t.Fatalf("expected SMTP sender when SMTP is configured, got %T", EmailSenderFromConfig(cfg))
	}
	if smtp.Host != "smtp.example.test" || smtp.Port != "587" || smtp.User != "user" || smtp.Pass != "pass" || smtp.From != "sales@example.test" {
		t.Fatalf("unexpected SMTP sender fields: %+v", smtp)
	}
}

func TestEmailSenderFromConfigMailjetFallback(t *testing.T) {
	cfg := config.Config{MailjetAPIKey: "key", MailjetAPISecret: "secret", MailjetFromEmail: "mailjet@example.test"}
	mailjet, ok := EmailSenderFromConfig(cfg).(*EmailMailjet)
	if !ok {
		t.Fatalf("expected Mailjet sender when SMTP is absent, got %T", EmailSenderFromConfig(cfg))
	}
	if mailjet.APIKey != "key" || mailjet.FromEmail != "mailjet@example.test" {
		t.Fatalf("unexpected Mailjet sender fields: %+v", mailjet)
	}
	if sender := EmailSenderFromConfig(config.Config{}); sender != nil {
		t.Fatalf("expected nil sender with no env email configuration, got %T", sender)
	}
}
