-- Legal holds that pause retention deletion for selected scopes.

CREATE TABLE legal_holds (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name         VARCHAR(160) NOT NULL,
  scope        VARCHAR(30) NOT NULL DEFAULT 'tenant'
               CHECK (scope IN ('tenant','audit','sessions','notifications','documents','customer','worker')),
  entity_id    UUID,
  reason       TEXT NOT NULL,
  matter_ref   VARCHAR(120) NOT NULL DEFAULT '',
  status       VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','released')),
  placed_by    UUID REFERENCES users(id) ON DELETE SET NULL,
  placed_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  released_by  UUID REFERENCES users(id) ON DELETE SET NULL,
  released_at  TIMESTAMPTZ,
  release_notes TEXT
);
CREATE INDEX legal_holds_active_idx ON legal_holds(tenant_id, scope) WHERE status='active';
