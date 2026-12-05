-- Worker advances/loans and payroll bonus, deduction, arrears and recovery.

ALTER TABLE payroll_lines
  ADD COLUMN base_amount NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN bonus NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN deductions NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN arrears NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN advance_recovery NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN loan_repayment NUMERIC(19,4) NOT NULL DEFAULT 0;

UPDATE payroll_lines SET base_amount = amount WHERE base_amount = 0;

CREATE TABLE worker_advances (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  worker_id          UUID NOT NULL,
  kind               VARCHAR(20) NOT NULL DEFAULT 'advance' CHECK (kind IN ('advance','loan')),
  principal          NUMERIC(19,4) NOT NULL CHECK (principal > 0),
  balance            NUMERIC(19,4) NOT NULL CHECK (balance >= 0),
  issued_on          DATE NOT NULL DEFAULT CURRENT_DATE,
  notes              TEXT,
  status             VARCHAR(20) NOT NULL DEFAULT 'open' CHECK (status IN ('open','closed')),
  created_by         UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, worker_id) REFERENCES workers(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX worker_advances_worker_idx ON worker_advances(tenant_id, worker_id, status);

CREATE TABLE payroll_adjustments (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  run_id     UUID NOT NULL REFERENCES payroll_runs(id) ON DELETE CASCADE,
  worker_id  UUID NOT NULL,
  type       VARCHAR(30) NOT NULL CHECK (type IN ('bonus','deduction','arrears','advance_recovery','loan_repayment')),
  amount     NUMERIC(19,4) NOT NULL CHECK (amount > 0),
  advance_id UUID REFERENCES worker_advances(id) ON DELETE SET NULL,
  notes      TEXT,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, worker_id) REFERENCES workers(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX payroll_adjustments_run_idx ON payroll_adjustments(tenant_id, run_id, worker_id);
