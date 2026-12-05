-- Sales targets, commission attribution and territory.

ALTER TABLE sales_orders
  ADD COLUMN sales_rep_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  ADD COLUMN territory VARCHAR(120);
CREATE INDEX sales_orders_rep_idx ON sales_orders(tenant_id, sales_rep_user_id, received_date);

CREATE TABLE sales_targets (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  rep_name           VARCHAR(160) NOT NULL,
  territory          VARCHAR(120),
  period_start       DATE NOT NULL,
  period_end         DATE NOT NULL,
  target_amount      NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (target_amount >= 0),
  commission_percent NUMERIC(9,4) NOT NULL DEFAULT 0 CHECK (commission_percent >= 0 AND commission_percent <= 100),
  status             VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','archived')),
  created_by         UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, user_id, period_start, period_end)
);
CREATE INDEX sales_targets_tenant_idx ON sales_targets(tenant_id, period_start DESC);
