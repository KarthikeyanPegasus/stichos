-- Courier booking, tracking pulls and inbound tracking webhooks.

ALTER TABLE tenant_integrations DROP CONSTRAINT IF EXISTS tenant_integrations_category_check;
ALTER TABLE tenant_integrations ADD CONSTRAINT tenant_integrations_category_check
  CHECK (category IN ('payment','calendar','notification','accounting','logistics'));

ALTER TABLE deliveries ADD COLUMN courier_provider VARCHAR(40);

CREATE TABLE courier_webhook_tokens (
  tenant_id UUID PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
  token     VARCHAR(80) NOT NULL UNIQUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE courier_webhook_events (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  provider    VARCHAR(40) NOT NULL,
  event_id    VARCHAR(200) NOT NULL,
  delivery_id UUID REFERENCES deliveries(id) ON DELETE SET NULL,
  status      VARCHAR(30),
  payload     JSONB NOT NULL DEFAULT '{}'::jsonb,
  received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, provider, event_id)
);
CREATE INDEX courier_webhook_events_delivery_idx ON courier_webhook_events(tenant_id, delivery_id, received_at DESC);
