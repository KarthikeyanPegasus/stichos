-- Inbound email/WhatsApp/webhook channels that create or update orders.

CREATE TABLE inbound_channels (
  id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id           UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name                VARCHAR(120) NOT NULL,
  channel             VARCHAR(20) NOT NULL DEFAULT 'webhook'
                      CHECK (channel IN ('webhook','whatsapp','email')),
  token_hash          TEXT NOT NULL UNIQUE,
  token_prefix        VARCHAR(12) NOT NULL,
  default_customer_id UUID REFERENCES customers(id) ON DELETE SET NULL,
  enabled             BOOLEAN NOT NULL DEFAULT TRUE,
  last_received_at    TIMESTAMPTZ,
  created_by          UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX inbound_channels_tenant_idx ON inbound_channels(tenant_id, created_at DESC);
