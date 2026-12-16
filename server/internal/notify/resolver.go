package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/secrets"
)

// ProviderResolver resolves the effective outbound provider for a channel.
// Super Admin configuration stored in notification_provider_configs takes
// precedence over the process-level environment fallback. Credentials are
// stored sealed and are never returned to callers.
type ProviderResolver struct {
	Pool     *pgxpool.Pool
	Sealer   *secrets.Sealer
	Fallback map[string]Sender
}

func (r *ProviderResolver) Sender(ctx context.Context, tenantID, channel string) Sender {
	if r == nil {
		return nil
	}
	if r.Pool != nil {
		if sender, configured, err := r.configuredSender(ctx, channel); err != nil {
			slog.Warn("notification provider configuration unavailable", "channel", channel, "error", err)
		} else if configured {
			return sender
		}
	}
	if r.Fallback != nil {
		return r.Fallback[channel]
	}
	return nil
}

// configuredSender returns (sender, true, nil) when a global provider row
// applies. A set of rows with none enabled intentionally disables global
// sending instead of silently falling back to environment credentials.
func (r *ProviderResolver) configuredSender(ctx context.Context, channel string) (Sender, bool, error) {
	providers := []string{"smtp", "mailjet"}
	if channel == "sms" {
		providers = []string{"webhook"}
	} else if channel == "whatsapp" {
		providers = []string{"whatsapp"}
	}
	rows, err := r.Pool.Query(ctx, `
		SELECT provider, enabled, config_sealed, from_name, from_email, reply_to
		FROM notification_provider_configs
		WHERE provider = ANY($1)
		ORDER BY CASE provider WHEN 'smtp' THEN 0 WHEN 'mailjet' THEN 1 ELSE 2 END`, providers)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	type configRow struct {
		provider, fromName, fromEmail, replyTo string
		enabled                                bool
		sealed                                 []byte
	}
	var configs []configRow
	for rows.Next() {
		var c configRow
		if err := rows.Scan(&c.provider, &c.enabled, &c.sealed, &c.fromName, &c.fromEmail, &c.replyTo); err != nil {
			return nil, false, err
		}
		configs = append(configs, c)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if len(configs) == 0 {
		return nil, false, nil
	}
	for _, c := range configs {
		if !c.enabled {
			continue
		}
		plain, err := r.Sealer.Open(c.sealed)
		if err != nil {
			return nil, true, fmt.Errorf("open provider credentials: %w", err)
		}
		config := map[string]any{}
		if len(plain) > 0 {
			if err := json.Unmarshal(plain, &config); err != nil {
				return nil, true, fmt.Errorf("decode provider configuration: %w", err)
			}
		}
		get := func(key string) string {
			value, _ := config[key].(string)
			return strings.TrimSpace(value)
		}
		switch c.provider {
		case "smtp":
			port := get("port")
			if port == "" {
				port = "587"
			}
			if get("host") == "" || c.fromEmail == "" {
				return nil, true, fmt.Errorf("smtp provider configuration is incomplete")
			}
			return &EmailSMTP{Host: get("host"), Port: port, User: get("user"), Pass: get("pass"),
				From: c.fromEmail, FromName: c.fromName}, true, nil
		case "mailjet":
			if get("api_key") == "" || get("api_secret") == "" || c.fromEmail == "" {
				return nil, true, fmt.Errorf("mailjet provider configuration is incomplete")
			}
			sender := NewMailjet(get("api_key"), get("api_secret"), c.fromEmail, c.fromName, get("sandbox") == "true")
			if endpoint := get("endpoint"); endpoint != "" {
				sender.Endpoint = endpoint
			}
			return sender, true, nil
		case "webhook":
			if get("url") == "" {
				return nil, true, fmt.Errorf("webhook provider configuration is incomplete")
			}
			return NewWebhook(channel, get("url"), get("token")), true, nil
		case "whatsapp":
			if get("phone_number_id") != "" && get("access_token") != "" {
				return NewWhatsAppCloud(get("phone_number_id"), get("access_token"), get("api_version")), true, nil
			}
			if get("url") != "" {
				return NewWebhook("whatsapp", get("url"), get("token")), true, nil
			}
			return nil, true, fmt.Errorf("whatsapp provider configuration is incomplete")
		}
	}
	return nil, true, nil
}
