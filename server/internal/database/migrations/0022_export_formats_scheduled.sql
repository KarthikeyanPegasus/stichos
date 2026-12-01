-- Export file formats and scheduled export delivery.

ALTER TABLE export_jobs ADD COLUMN format VARCHAR(10) NOT NULL DEFAULT 'csv';
ALTER TABLE export_jobs ADD COLUMN mime_type VARCHAR(120) NOT NULL DEFAULT 'text/csv';
ALTER TABLE export_jobs ADD COLUMN content_bytea BYTEA;

CREATE TABLE scheduled_exports (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  dataset      VARCHAR(60) NOT NULL,
  format       VARCHAR(10) NOT NULL DEFAULT 'csv',
  frequency    VARCHAR(20) NOT NULL DEFAULT 'weekly'
               CHECK (frequency IN ('daily','weekly','monthly')),
  next_run_at  TIMESTAMPTZ NOT NULL,
  last_run_at  TIMESTAMPTZ,
  active       BOOLEAN NOT NULL DEFAULT TRUE,
  created_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX scheduled_exports_due_idx ON scheduled_exports(next_run_at) WHERE active;
