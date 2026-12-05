-- Monthly sales budgets for target vs actual and forecast.

CREATE TABLE sales_budgets (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  month_start DATE NOT NULL,
  amount      NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (amount >= 0),
  notes       TEXT,
  created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, month_start)
);
CREATE INDEX sales_budgets_tenant_idx ON sales_budgets(tenant_id, month_start DESC);
