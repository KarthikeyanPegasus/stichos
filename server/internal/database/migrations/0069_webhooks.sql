-- Tenant webhook subscriptions and delivery log for Zapier-style automation.

CREATE TABLE webhook_subscriptions (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  url             TEXT NOT NULL,
  secret_sealed   TEXT NOT NULL,
  description     VARCHAR(240) NOT NULL DEFAULT '',
  event_keys      JSONB NOT NULL DEFAULT '[]'::jsonb,
  enabled         BOOLEAN NOT NULL DEFAULT TRUE,
  failure_count   INT NOT NULL DEFAULT 0,
  last_status     VARCHAR(30),
  last_attempt_at TIMESTAMPTZ,
  created_by      UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX webhook_subscriptions_tenant_idx ON webhook_subscriptions(tenant_id, enabled);

CREATE TABLE webhook_deliveries (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  subscription_id UUID NOT NULL REFERENCES webhook_subscriptions(id) ON DELETE CASCADE,
  event_id        UUID,
  event_key       VARCHAR(120) NOT NULL,
  payload         JSONB NOT NULL DEFAULT '{}'::jsonb,
  status          VARCHAR(20) NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending','delivered','failed')),
  attempts        INT NOT NULL DEFAULT 0,
  response_status INT,
  last_error      TEXT,
  next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  delivered_at    TIMESTAMPTZ,
  UNIQUE (subscription_id, event_id)
);
CREATE INDEX webhook_deliveries_pending_idx ON webhook_deliveries(status, next_attempt_at);
CREATE INDEX webhook_deliveries_subscription_idx ON webhook_deliveries(tenant_id, subscription_id, created_at DESC);
