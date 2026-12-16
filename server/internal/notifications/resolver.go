package notifications

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"
)

type querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// EventDef is a row of the centralized notification event registry.
type EventDef struct {
	Key                    string
	Name                   string
	Description            string
	Module                 string
	Category               string
	AllowedChannels        []string
	DefaultChannels        []string
	DefaultRoles           []string
	DefaultTemplateKey     string
	Enabled                bool
	Mandatory              bool
	OrgCustomizable        bool
	CustomerSupported      bool
	DefaultCustomerEnabled bool
	Priority               string
	Registered             bool
}

// Resolution is the effective configuration after applying global mandatory
// policies, then organization overrides, then global defaults.
type Resolution struct {
	Event           EventDef
	Enabled         bool
	Channels        []string
	Roles           []string
	Users           []string
	RecipientsSet   bool
	CustomerEnabled bool
	TemplateKey     string
	Mandatory       bool
}

func fallbackEvent(key string) EventDef {
	group := strings.Split(key, ".")[0]
	if group == "" {
		group = "general"
	}
	return EventDef{
		Key: key, Name: key, Description: "Notification event " + key, Module: group, Category: group,
		AllowedChannels: []string{"in_app", "email", "sms", "whatsapp"},
		DefaultChannels: []string{"in_app"}, DefaultRoles: []string{"owner", "manager"},
		DefaultTemplateKey: "generic_update", Enabled: true, OrgCustomizable: true, Priority: "normal",
	}
}

func decodeStrings(raw []byte, fallback []string) []string {
	if len(raw) == 0 {
		return append([]string(nil), fallback...)
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return append([]string(nil), fallback...)
	}
	return out
}

// LoadEvent returns a registry row, or a compatible generic definition for
// legacy/custom outbox events that have not been registered yet.
func LoadEvent(ctx context.Context, q querier, key string) (EventDef, error) {
	def := fallbackEvent(key)
	var allowed, defaults, roles []byte
	var template *string
	err := q.QueryRow(ctx, `
		SELECT key, name, description, module, category, allowed_channels, default_channels,
		       default_recipient_roles, default_template_key, enabled, mandatory, org_customizable,
		       customer_supported, default_customer_enabled, priority
		FROM notification_events WHERE key=$1`, key).
		Scan(&def.Key, &def.Name, &def.Description, &def.Module, &def.Category, &allowed, &defaults,
			&roles, &template, &def.Enabled, &def.Mandatory, &def.OrgCustomizable,
			&def.CustomerSupported, &def.DefaultCustomerEnabled, &def.Priority)
	if err == pgx.ErrNoRows {
		return def, nil
	}
	if err != nil {
		return EventDef{}, err
	}
	def.Registered = true
	def.AllowedChannels = decodeStrings(allowed, def.AllowedChannels)
	def.DefaultChannels = decodeStrings(defaults, []string{"in_app"})
	def.DefaultRoles = decodeStrings(roles, []string{"owner", "manager"})
	if template != nil {
		def.DefaultTemplateKey = *template
	}
	return def, nil
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func uniqueStrings(values []string, allowed []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		if len(allowed) > 0 && !contains(allowed, value) {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// Resolve applies the configuration hierarchy:
//  1. Global mandatory / disabled policy
//  2. Organization settings, legacy tenant rules and recipient selection
//  3. Global defaults
func Resolve(ctx context.Context, q querier, tenantID, eventKey string) (Resolution, error) {
	def, err := LoadEvent(ctx, q, eventKey)
	if err != nil {
		return Resolution{}, err
	}
	res := Resolution{
		Event:           def,
		Enabled:         def.Enabled,
		Channels:        append([]string(nil), def.DefaultChannels...),
		Roles:           append([]string(nil), def.DefaultRoles...),
		CustomerEnabled: def.CustomerSupported && def.DefaultCustomerEnabled,
		TemplateKey:     def.DefaultTemplateKey,
		Mandatory:       def.Mandatory,
	}
	customizable := !def.Registered || def.OrgCustomizable

	// Legacy tenant rules remain honoured when no new organization override
	// exists, preserving existing workflows and tests.
	var legacyEnabled bool
	var legacyChannelsRaw []byte
	legacyFound := true
	err = q.QueryRow(ctx, `SELECT enabled, channels FROM notification_rules WHERE tenant_id=$1 AND event_key=$2`,
		tenantID, eventKey).Scan(&legacyEnabled, &legacyChannelsRaw)
	if err == pgx.ErrNoRows {
		legacyFound = false
	} else if err != nil {
		return Resolution{}, err
	}

	var orgEnabled *bool
	var orgChannelsRaw []byte
	var orgTemplate *string
	var recipientsCustomized bool
	orgFound := true
	err = q.QueryRow(ctx, `
		SELECT enabled, channels, template_key, recipients_customized
		FROM organization_notification_settings WHERE tenant_id=$1 AND event_key=$2`,
		tenantID, eventKey).Scan(&orgEnabled, &orgChannelsRaw, &orgTemplate, &recipientsCustomized)
	if err == pgx.ErrNoRows {
		orgFound = false
	} else if err != nil {
		return Resolution{}, err
	}

	if customizable {
		if legacyFound {
			res.Enabled = legacyEnabled
			if len(legacyChannelsRaw) > 0 {
				res.Channels = decodeStrings(legacyChannelsRaw, res.Channels)
			}
		}
		if orgFound {
			if orgEnabled != nil {
				res.Enabled = *orgEnabled
			}
			if len(orgChannelsRaw) > 0 {
				res.Channels = decodeStrings(orgChannelsRaw, res.Channels)
			}
			if orgTemplate != nil && strings.TrimSpace(*orgTemplate) != "" {
				res.TemplateKey = strings.TrimSpace(*orgTemplate)
			}
		}
		if def.Mandatory {
			// A mandatory event may not be disabled by an organization even if
			// an older row says otherwise.
			res.Enabled = def.Enabled
		}
		if !def.Enabled {
			res.Enabled = false
		}
		res.Channels = uniqueStrings(res.Channels, def.AllowedChannels)
		if len(res.Channels) == 0 && def.Mandatory && def.Enabled {
			res.Channels = uniqueStrings(def.DefaultChannels, def.AllowedChannels)
		}

		roleRows, err := q.Query(ctx, `SELECT role_code FROM notification_recipient_rules WHERE tenant_id=$1 AND event_key=$2 ORDER BY role_code`, tenantID, eventKey)
		if err != nil {
			return Resolution{}, err
		}
		var orgRoles []string
		for roleRows.Next() {
			var role string
			if err := roleRows.Scan(&role); err != nil {
				roleRows.Close()
				return Resolution{}, err
			}
			orgRoles = append(orgRoles, role)
		}
		roleRows.Close()
		if err := roleRows.Err(); err != nil {
			return Resolution{}, err
		}
		userRows, err := q.Query(ctx, `SELECT user_id::text FROM notification_recipient_users WHERE tenant_id=$1 AND event_key=$2`, tenantID, eventKey)
		if err != nil {
			return Resolution{}, err
		}
		var orgUsers []string
		for userRows.Next() {
			var id string
			if err := userRows.Scan(&id); err != nil {
				userRows.Close()
				return Resolution{}, err
			}
			orgUsers = append(orgUsers, id)
		}
		userRows.Close()
		if err := userRows.Err(); err != nil {
			return Resolution{}, err
		}
		if (orgFound && recipientsCustomized) || len(orgRoles) > 0 || len(orgUsers) > 0 {
			res.RecipientsSet = true
			res.Roles = orgRoles
			res.Users = orgUsers
		}
		if def.CustomerSupported {
			var customerEnabled *bool
			err = q.QueryRow(ctx, `
				SELECT enabled FROM organization_customer_notifications WHERE tenant_id=$1 AND event_key=$2`,
				tenantID, eventKey).Scan(&customerEnabled)
			if err != nil && err != pgx.ErrNoRows {
				return Resolution{}, err
			}
			if err == nil && customerEnabled != nil {
				res.CustomerEnabled = *customerEnabled
			}
		}
	} else {
		res.Channels = uniqueStrings(res.Channels, def.AllowedChannels)
	}
	if !def.CustomerSupported || !res.Enabled {
		res.CustomerEnabled = false
	}
	return res, nil
}
