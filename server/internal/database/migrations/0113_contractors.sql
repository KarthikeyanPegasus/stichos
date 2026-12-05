-- Contractor teams, output capture and settlement.

CREATE TABLE contractors (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code          VARCHAR(40) NOT NULL,
  name          VARCHAR(160) NOT NULL,
  phone         VARCHAR(32),
  specialty     VARCHAR(120),
  rate_type     VARCHAR(20) NOT NULL DEFAULT 'per_piece'
                CHECK (rate_type IN ('per_piece','per_hour','per_day','fixed')),
  rate          NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (rate >= 0),
  status        VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  notes         TEXT,
  created_by    UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code)
);
CREATE INDEX contractors_tenant_status_idx ON contractors(tenant_id, status, name);

CREATE TABLE contractor_settlements (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  settlement_number VARCHAR(40) NOT NULL,
  contractor_id    UUID NOT NULL REFERENCES contractors(id) ON DELETE CASCADE,
  period_start     DATE NOT NULL,
  period_end       DATE NOT NULL,
  output_amount    NUMERIC(19,4) NOT NULL DEFAULT 0,
  deductions       NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (deductions >= 0),
  net_amount       NUMERIC(19,4) NOT NULL DEFAULT 0,
  status           VARCHAR(20) NOT NULL DEFAULT 'draft'
                   CHECK (status IN ('draft','approved','paid','cancelled')),
  notes            TEXT,
  created_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_by      UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_at      TIMESTAMPTZ,
  paid_at          TIMESTAMPTZ,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (period_end >= period_start),
  UNIQUE (tenant_id, settlement_number)
);
CREATE INDEX contractor_settlements_contractor_idx ON contractor_settlements(tenant_id, contractor_id, period_start DESC);

CREATE TABLE contractor_outputs (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  contractor_id    UUID NOT NULL REFERENCES contractors(id) ON DELETE CASCADE,
  work_order_id    UUID,
  operation        VARCHAR(200) NOT NULL,
  output_date      DATE NOT NULL DEFAULT CURRENT_DATE,
  quantity         NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (quantity >= 0),
  rejected_quantity NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (rejected_quantity >= 0),
  hours            NUMERIC(9,2) NOT NULL DEFAULT 0 CHECK (hours >= 0),
  rate             NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (rate >= 0),
  amount           NUMERIC(19,4) NOT NULL DEFAULT 0,
  status           VARCHAR(20) NOT NULL DEFAULT 'pending'
                   CHECK (status IN ('pending','approved','settled','cancelled')),
  settlement_id    UUID REFERENCES contractor_settlements(id) ON DELETE SET NULL,
  notes            TEXT,
  created_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_by      UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_at      TIMESTAMPTZ,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (work_order_id) REFERENCES work_orders(id) ON DELETE SET NULL
);
CREATE INDEX contractor_outputs_contractor_idx ON contractor_outputs(tenant_id, contractor_id, output_date DESC);
CREATE INDEX contractor_outputs_status_idx ON contractor_outputs(tenant_id, status, output_date);
