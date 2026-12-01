-- Attachments, import jobs and export jobs.

CREATE TABLE attachments (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  object_key        TEXT NOT NULL,
  original_filename VARCHAR(255) NOT NULL,
  mime_type         VARCHAR(120) NOT NULL,
  size_bytes        BIGINT NOT NULL CHECK (size_bytes >= 0),
  checksum          CHAR(64) NOT NULL,
  entity_type       VARCHAR(80),
  entity_id         UUID,
  uploaded_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  scan_status       VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (scan_status IN ('pending','clean','infected','failed')),
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, object_key)
);
CREATE INDEX attachments_tenant_entity_idx ON attachments(tenant_id, entity_type, entity_id, created_at DESC);

CREATE TABLE import_jobs (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  import_type  VARCHAR(40) NOT NULL,
  file_name    VARCHAR(255) NOT NULL,
  status       VARCHAR(20) NOT NULL DEFAULT 'validated'
               CHECK (status IN ('validated','importing','completed','failed','cancelled')),
  total_rows   INT NOT NULL DEFAULT 0,
  valid_rows   INT NOT NULL DEFAULT 0,
  error_rows   INT NOT NULL DEFAULT 0,
  imported_rows INT NOT NULL DEFAULT 0,
  created_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  completed_at TIMESTAMPTZ
);
CREATE INDEX import_jobs_tenant_idx ON import_jobs(tenant_id, created_at DESC);

CREATE TABLE import_job_rows (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  job_id        UUID NOT NULL REFERENCES import_jobs(id) ON DELETE CASCADE,
  row_number    INT NOT NULL,
  source_json   JSONB NOT NULL,
  normalized_json JSONB,
  status        VARCHAR(20) NOT NULL DEFAULT 'valid'
                CHECK (status IN ('valid','error','imported','skipped')),
  error_message TEXT
);
CREATE INDEX import_job_rows_job_idx ON import_job_rows(tenant_id, job_id, row_number);

CREATE TABLE export_jobs (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  dataset      VARCHAR(60) NOT NULL,
  file_name    VARCHAR(255) NOT NULL,
  status       VARCHAR(20) NOT NULL DEFAULT 'completed' CHECK (status IN ('queued','completed','failed')),
  row_count    INT NOT NULL DEFAULT 0,
  content      TEXT,
  created_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO permissions (code, module, action, description) VALUES
  ('documents.view', 'documents', 'view', 'View and download attachments'),
  ('documents.create', 'documents', 'create', 'Upload attachments'),
  ('documents.delete', 'documents', 'delete', 'Delete attachments'),
  ('data.import', 'data', 'import', 'Import spreadsheet data'),
  ('data.export', 'data', 'export', 'Export tenant data')
ON CONFLICT (code) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r CROSS JOIN permissions p
WHERE r.code IN ('owner','manager','sales','accountant','storekeeper','production','quality','dispatch')
  AND p.code IN ('documents.view','documents.create','documents.delete','data.import','data.export')
ON CONFLICT DO NOTHING;
