-- Training records and richer skill assignments.

ALTER TABLE worker_skills
  ADD COLUMN tenant_id UUID REFERENCES tenants(id) ON DELETE CASCADE,
  ADD COLUMN certified_on DATE,
  ADD COLUMN years_experience NUMERIC(5,2),
  ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT now();
UPDATE worker_skills ws SET tenant_id=w.tenant_id FROM workers w WHERE w.id=ws.worker_id;

CREATE TABLE training_records (
  id                     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id              UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  worker_id              UUID NOT NULL,
  title                  VARCHAR(200) NOT NULL,
  provider               VARCHAR(160) NOT NULL DEFAULT '',
  training_date          DATE NOT NULL,
  expiry_date            DATE,
  status                 VARCHAR(20) NOT NULL DEFAULT 'completed'
                         CHECK (status IN ('scheduled','completed','expired','cancelled')),
  certificate_attachment_id UUID REFERENCES attachments(id) ON DELETE SET NULL,
  notes                  TEXT,
  created_by             UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, worker_id) REFERENCES workers(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX training_records_worker_idx ON training_records(tenant_id, worker_id, training_date DESC);
CREATE INDEX training_records_expiry_idx ON training_records(tenant_id, expiry_date) WHERE expiry_date IS NOT NULL;
