-- Saved custom report definitions.

CREATE TABLE custom_reports (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name        VARCHAR(120) NOT NULL,
  description VARCHAR(240) NOT NULL DEFAULT '',
  source      VARCHAR(40) NOT NULL,
  columns     JSONB NOT NULL DEFAULT '[]'::jsonb,
  aggregate   VARCHAR(20) NOT NULL DEFAULT 'rows',
  metric      VARCHAR(60),
  group_by    VARCHAR(60),
  is_shared   BOOLEAN NOT NULL DEFAULT FALSE,
  created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, created_by, name)
);
CREATE INDEX custom_reports_tenant_idx ON custom_reports(tenant_id, is_shared);
