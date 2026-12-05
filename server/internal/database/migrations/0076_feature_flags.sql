-- Platform feature flags with plan targeting, percentage rollout and tenant overrides.

CREATE TABLE feature_flags (
  key             VARCHAR(80) PRIMARY KEY,
  name            VARCHAR(160) NOT NULL,
  description     TEXT NOT NULL DEFAULT '',
  default_enabled BOOLEAN NOT NULL DEFAULT FALSE,
  rollout_percent INT NOT NULL DEFAULT 0 CHECK (rollout_percent >= 0 AND rollout_percent <= 100),
  plan_codes      JSONB NOT NULL DEFAULT '[]'::jsonb,
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE tenant_feature_overrides (
  tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  flag_key  VARCHAR(80) NOT NULL REFERENCES feature_flags(key) ON DELETE CASCADE,
  enabled   BOOLEAN NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, flag_key)
);

INSERT INTO feature_flags (key, name, description, default_enabled, rollout_percent, plan_codes) VALUES
  ('custom_reports', 'Custom report builder', 'Enables the report builder tab for a tenant.', TRUE, 100, '[]'::jsonb),
  ('whatsapp_notifications', 'WhatsApp notifications', 'Staged rollout for WhatsApp delivery.', FALSE, 10, '[]'::jsonb)
ON CONFLICT (key) DO NOTHING;
