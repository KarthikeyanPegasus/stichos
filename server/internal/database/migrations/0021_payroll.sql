-- Payroll runs and worker wage lines.

CREATE TABLE payroll_runs (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  period_start DATE NOT NULL,
  period_end   DATE NOT NULL,
  status       VARCHAR(20) NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','approved','posted','cancelled')),
  total_amount NUMERIC(19,4) NOT NULL DEFAULT 0,
  created_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_by  UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_at  TIMESTAMPTZ,
  posted_at    TIMESTAMPTZ,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (period_end >= period_start)
);
CREATE INDEX payroll_runs_tenant_period_idx ON payroll_runs(tenant_id, period_start DESC);

CREATE TABLE payroll_lines (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  run_id        UUID NOT NULL REFERENCES payroll_runs(id) ON DELETE CASCADE,
  worker_id     UUID NOT NULL,
  worker_name   VARCHAR(160) NOT NULL,
  wage_type     VARCHAR(20) NOT NULL,
  rate          NUMERIC(19,4) NOT NULL,
  paid_days     NUMERIC(6,2) NOT NULL DEFAULT 0,
  hours         NUMERIC(9,2) NOT NULL DEFAULT 0,
  overtime_hours NUMERIC(9,2) NOT NULL DEFAULT 0,
  piece_quantity NUMERIC(20,6) NOT NULL DEFAULT 0,
  amount        NUMERIC(19,4) NOT NULL,
  notes         TEXT,
  FOREIGN KEY (tenant_id, worker_id) REFERENCES workers(tenant_id, id)
);
CREATE INDEX payroll_lines_run_idx ON payroll_lines(tenant_id, run_id);
