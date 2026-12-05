-- Guided opening balances for stock, receivables and payables.

CREATE TABLE opening_balances (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  as_of_date   DATE NOT NULL,
  status       VARCHAR(20) NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted')),
  notes        TEXT,
  created_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  posted_by    UUID REFERENCES users(id) ON DELETE SET NULL,
  posted_at    TIMESTAMPTZ,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX opening_balances_draft_idx ON opening_balances(tenant_id)
  WHERE status = 'draft';

CREATE TABLE opening_balance_lines (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  balance_id  UUID NOT NULL REFERENCES opening_balances(id) ON DELETE CASCADE,
  category    VARCHAR(20) NOT NULL CHECK (category IN ('stock','receivable','payable')),
  material_id UUID,
  customer_id UUID,
  supplier_id UUID,
  quantity    NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (quantity >= 0),
  unit_cost   NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (unit_cost >= 0),
  amount      NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (amount >= 0),
  reference   VARCHAR(160),
  notes       TEXT,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX opening_balance_lines_balance_idx ON opening_balance_lines(tenant_id, balance_id);
