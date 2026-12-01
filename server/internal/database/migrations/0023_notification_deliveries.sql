-- External notification delivery attempts with retry and idempotency.

CREATE TABLE notification_deliveries (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  notification_id   UUID NOT NULL REFERENCES notifications(id) ON DELETE CASCADE,
  recipient_user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  channel           VARCHAR(20) NOT NULL CHECK (channel IN ('email','sms','whatsapp')),
  destination_ref   VARCHAR(255) NOT NULL,
  provider          VARCHAR(60) NOT NULL DEFAULT '',
  status            VARCHAR(20) NOT NULL DEFAULT 'queued'
                    CHECK (status IN ('queued','processing','sent','delivered','failed')),
  attempts          INT NOT NULL DEFAULT 0,
  next_attempt_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  sent_at           TIMESTAMPTZ,
  provider_message_id VARCHAR(255),
  error_code        VARCHAR(80),
  error_detail_redacted TEXT,
  idempotency_key   VARCHAR(255) NOT NULL UNIQUE,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX notification_deliveries_due_idx ON notification_deliveries(status, next_attempt_at);
CREATE INDEX notification_deliveries_tenant_idx ON notification_deliveries(tenant_id, created_at DESC);
