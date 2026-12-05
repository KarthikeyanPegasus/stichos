-- Cycle-count schedules and variance approvals.

ALTER TABLE stock_counts ADD COLUMN schedule_id UUID;
ALTER TABLE stock_counts ADD COLUMN variance_value NUMERIC(19,4) NOT NULL DEFAULT 0;

CREATE TABLE cycle_count_schedules (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name             VARCHAR(160) NOT NULL,
  location_id      UUID NOT NULL,
  frequency        VARCHAR(20) NOT NULL DEFAULT 'weekly' CHECK (frequency IN ('daily','weekly','monthly')),
  next_due         DATE NOT NULL DEFAULT CURRENT_DATE,
  assignee_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  active           BOOLEAN NOT NULL DEFAULT TRUE,
  last_started_at  TIMESTAMPTZ,
  created_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, location_id) REFERENCES warehouses(tenant_id, id)
);
CREATE INDEX cycle_count_schedules_due_idx ON cycle_count_schedules(next_due) WHERE active;

CREATE TABLE stock_count_approvals (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  count_id       UUID NOT NULL UNIQUE REFERENCES stock_counts(id) ON DELETE CASCADE,
  status         VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected')),
  variance_value NUMERIC(19,4) NOT NULL DEFAULT 0,
  threshold      NUMERIC(19,4) NOT NULL DEFAULT 0,
  requested_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  decided_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  reason         TEXT,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  decided_at     TIMESTAMPTZ
);
