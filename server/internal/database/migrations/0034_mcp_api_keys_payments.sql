-- API keys for the exposed MCP server, calendar feeds and payment attempts.

CREATE TABLE tenant_api_keys (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name        VARCHAR(120) NOT NULL,
  key_prefix  VARCHAR(20) NOT NULL,
  key_hash    CHAR(64) NOT NULL,
  scopes      TEXT[] NOT NULL DEFAULT '{}',
  last_used_at TIMESTAMPTZ,
  expires_at  TIMESTAMPTZ,
  revoked_at  TIMESTAMPTZ,
  created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (key_hash)
);
CREATE INDEX tenant_api_keys_tenant_idx ON tenant_api_keys(tenant_id, created_at DESC);

CREATE TABLE tenant_calendar_feeds (
  tenant_id  UUID PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
  token      VARCHAR(64) NOT NULL UNIQUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE payment_attempts (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  invoice_id        UUID,
  provider          VARCHAR(40) NOT NULL,
  provider_order_id VARCHAR(200),
  amount            NUMERIC(19,4) NOT NULL,
  currency          CHAR(3) NOT NULL DEFAULT 'INR',
  status            VARCHAR(24) NOT NULL DEFAULT 'created',
  checkout_url      TEXT,
  raw               JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_by        UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX payment_attempts_tenant_invoice_idx ON payment_attempts(tenant_id, invoice_id, created_at DESC);
CREATE INDEX payment_attempts_provider_order_idx ON payment_attempts(provider, provider_order_id);

ALTER TABLE tenant_integrations
  ADD COLUMN last_checked_at TIMESTAMPTZ,
  ADD COLUMN status_message TEXT;
