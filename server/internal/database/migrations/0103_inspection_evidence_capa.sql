-- Inspection photos/annotations and corrective/preventive actions.

CREATE TABLE qc_inspection_photos (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  inspection_id UUID NOT NULL REFERENCES qc_inspections(id) ON DELETE CASCADE,
  defect_id     UUID REFERENCES defects(id) ON DELETE SET NULL,
  attachment_id UUID NOT NULL REFERENCES attachments(id) ON DELETE CASCADE,
  caption       VARCHAR(240) NOT NULL DEFAULT '',
  annotation    JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_by    UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX qc_inspection_photos_idx ON qc_inspection_photos(tenant_id, inspection_id, created_at DESC);

CREATE TABLE capa_actions (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  capa_number        VARCHAR(40) NOT NULL,
  title              VARCHAR(200) NOT NULL,
  source_type        VARCHAR(30) NOT NULL DEFAULT 'inspection'
                     CHECK (source_type IN ('inspection','defect','complaint','other')),
  inspection_id      UUID REFERENCES qc_inspections(id) ON DELETE SET NULL,
  defect_id          UUID REFERENCES defects(id) ON DELETE SET NULL,
  complaint_id       UUID REFERENCES customer_complaints(id) ON DELETE SET NULL,
  problem            TEXT NOT NULL,
  root_cause         TEXT,
  corrective_action  TEXT,
  preventive_action  TEXT,
  owner_user_id      UUID REFERENCES users(id) ON DELETE SET NULL,
  due_date           DATE,
  status             VARCHAR(20) NOT NULL DEFAULT 'open'
                     CHECK (status IN ('open','in_progress','verification','closed','cancelled')),
  effectiveness_notes TEXT,
  created_by         UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  closed_at          TIMESTAMPTZ,
  UNIQUE (tenant_id, capa_number)
);
CREATE INDEX capa_actions_status_idx ON capa_actions(tenant_id, status, due_date);
