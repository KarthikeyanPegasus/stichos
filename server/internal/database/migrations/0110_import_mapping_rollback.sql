-- Guided import column mapping and import rollback tracking.

ALTER TABLE import_jobs
  ADD COLUMN column_mapping JSONB NOT NULL DEFAULT '{}'::jsonb,
  ADD COLUMN rollback_status VARCHAR(20)
    CHECK (rollback_status IS NULL OR rollback_status IN ('partial','rolled_back','failed')),
  ADD COLUMN rolled_back_at TIMESTAMPTZ,
  ADD COLUMN rollback_message TEXT;

ALTER TABLE import_jobs DROP CONSTRAINT IF EXISTS import_jobs_status_check;
ALTER TABLE import_jobs ADD CONSTRAINT import_jobs_status_check
  CHECK (status IN ('validated','importing','completed','failed','cancelled'));

CREATE TABLE import_job_entities (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  job_id      UUID NOT NULL REFERENCES import_jobs(id) ON DELETE CASCADE,
  row_id      UUID REFERENCES import_job_rows(id) ON DELETE CASCADE,
  entity_type VARCHAR(40) NOT NULL,
  entity_id   UUID NOT NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX import_job_entities_job_idx ON import_job_entities(tenant_id, job_id, created_at);
