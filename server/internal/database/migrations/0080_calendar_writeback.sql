-- Two-way calendar write-back: local events plus pulled provider events.

CREATE TABLE calendar_local_events (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  title             VARCHAR(240) NOT NULL,
  description       TEXT NOT NULL DEFAULT '',
  event_date        DATE NOT NULL,
  source            VARCHAR(40) NOT NULL DEFAULT 'local',
  sync_provider     VARCHAR(40),
  external_id       VARCHAR(300),
  external_updated_at TIMESTAMPTZ,
  last_synced_at    TIMESTAMPTZ,
  created_by        UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX calendar_local_events_range_idx ON calendar_local_events(tenant_id, event_date);
CREATE UNIQUE INDEX calendar_local_events_external_idx
  ON calendar_local_events(tenant_id, source, external_id) WHERE external_id IS NOT NULL;
