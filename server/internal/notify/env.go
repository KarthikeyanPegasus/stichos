package notify

import "github.com/sewio/sewio/internal/config"

// EmailSenderFromConfig builds the environment-configured email sender.
// When SMTP is configured in the environment it is always preferred so sales,
// customer, staff, buyer and CRM emails all use the same configured SMTP
// transport. Mailjet is used only when SMTP is not configured.
func EmailSenderFromConfig(cfg config.Config) Sender {
	if cfg.SMTPHost != "" && cfg.SMTPFrom != "" {
		return &EmailSMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort, User: cfg.SMTPUser, Pass: cfg.SMTPPass, From: cfg.SMTPFrom}
	}
	if cfg.MailjetEnabled() {
		m := NewMailjet(cfg.MailjetAPIKey, cfg.MailjetAPISecret, cfg.MailjetFromEmail, cfg.MailjetFromName, cfg.MailjetSandbox)
		if cfg.MailjetEndpoint != "" {
			m.Endpoint = cfg.MailjetEndpoint
		}
		return m
	}
	return nil
}
