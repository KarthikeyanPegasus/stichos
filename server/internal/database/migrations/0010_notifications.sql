-- In-app notifications, delivery preferences and tenant notification rules.

CREATE TABLE notifications (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  recipient_user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  event_key         VARCHAR(120) NOT NULL,
  entity_type       VARCHAR(80),
  entity_id         UUID,
  title             VARCHAR(240) NOT NULL,
  body              TEXT NOT NULL DEFAULT '',
  priority          VARCHAR(10) NOT NULL DEFAULT 'normal' CHECK (priority IN ('urgent','high','normal','low')),
  channel           VARCHAR(20) NOT NULL DEFAULT 'in_app',
  read_at           TIMESTAMPTZ,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX notifications_recipient_idx ON notifications(tenant_id, recipient_user_id, read_at, created_at DESC);

CREATE TABLE notification_preferences (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  event_group VARCHAR(60) NOT NULL,
  in_app      BOOLEAN NOT NULL DEFAULT TRUE,
  email       BOOLEAN NOT NULL DEFAULT FALSE,
  digest      BOOLEAN NOT NULL DEFAULT FALSE,
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, user_id, event_group)
);

CREATE TABLE notification_rules (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  event_key  VARCHAR(120) NOT NULL,
  enabled    BOOLEAN NOT NULL DEFAULT TRUE,
  channels   JSONB NOT NULL DEFAULT '["in_app"]'::jsonb,
  priority   VARCHAR(10) NOT NULL DEFAULT 'normal',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, event_key)
);
