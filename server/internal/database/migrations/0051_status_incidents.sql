-- Public status page, incidents and incident communication.

CREATE TABLE service_incidents (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  title            VARCHAR(200) NOT NULL,
  severity         VARCHAR(20) NOT NULL DEFAULT 'minor'
                   CHECK (severity IN ('minor','major','critical','maintenance')),
  status           VARCHAR(30) NOT NULL DEFAULT 'investigating'
                   CHECK (status IN ('investigating','identified','monitoring','resolved','maintenance')),
  impact_summary   TEXT NOT NULL,
  components       JSONB NOT NULL DEFAULT '[]'::jsonb,
  started_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  resolved_at      TIMESTAMPTZ,
  created_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX service_incidents_active_idx ON service_incidents(status, started_at DESC);
CREATE INDEX service_incidents_started_idx ON service_incidents(started_at DESC);

CREATE TABLE incident_updates (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  incident_id UUID NOT NULL REFERENCES service_incidents(id) ON DELETE CASCADE,
  status      VARCHAR(30) NOT NULL
              CHECK (status IN ('investigating','identified','monitoring','resolved','maintenance')),
  body        TEXT NOT NULL,
  created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX incident_updates_incident_idx ON incident_updates(incident_id, created_at);
