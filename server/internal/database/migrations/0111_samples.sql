-- Sample and development tracking.

CREATE TABLE samples (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  sample_number    VARCHAR(40) NOT NULL,
  customer_id      UUID REFERENCES customers(id) ON DELETE SET NULL,
  style_name       VARCHAR(200) NOT NULL,
  description      TEXT,
  status           VARCHAR(30) NOT NULL DEFAULT 'requested'
                   CHECK (status IN ('requested','in_development','submitted','approved','rejected','cancelled')),
  current_revision INT NOT NULL DEFAULT 1 CHECK (current_revision > 0),
  requested_date   DATE NOT NULL DEFAULT CURRENT_DATE,
  due_date         DATE,
  approved_by      UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_at      TIMESTAMPTZ,
  rejection_reason TEXT,
  created_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  updated_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  version          INT NOT NULL DEFAULT 1,
  UNIQUE (tenant_id, sample_number)
);
CREATE INDEX samples_tenant_status_idx ON samples(tenant_id, status, created_at DESC);

CREATE TABLE sample_revisions (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  sample_id       UUID NOT NULL REFERENCES samples(id) ON DELETE CASCADE,
  revision_number INT NOT NULL CHECK (revision_number > 0),
  notes           TEXT,
  status          VARCHAR(20) NOT NULL DEFAULT 'draft'
                  CHECK (status IN ('draft','submitted','approved','rejected')),
  submitted_at    TIMESTAMPTZ,
  reviewer_notes  TEXT,
  decided_by      UUID REFERENCES users(id) ON DELETE SET NULL,
  decided_at      TIMESTAMPTZ,
  created_by      UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, sample_id, revision_number)
);
CREATE INDEX sample_revisions_sample_idx ON sample_revisions(tenant_id, sample_id, revision_number DESC);
