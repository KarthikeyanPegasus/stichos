-- Sales order approval rules and credit-hold state.

ALTER TABLE sales_orders
  ADD COLUMN approval_status VARCHAR(20) NOT NULL DEFAULT 'approved'
    CHECK (approval_status IN ('pending','approved','rejected')),
  ADD COLUMN credit_hold BOOLEAN NOT NULL DEFAULT FALSE,
  ADD COLUMN approval_notes TEXT,
  ADD COLUMN approved_by UUID REFERENCES users(id) ON DELETE SET NULL,
  ADD COLUMN approved_at TIMESTAMPTZ;

CREATE TABLE order_approval_rules (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name         VARCHAR(120) NOT NULL,
  min_amount   NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (min_amount >= 0),
  max_amount   NUMERIC(19,4),
  active       BOOLEAN NOT NULL DEFAULT TRUE,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, name)
);
CREATE INDEX sales_orders_approval_idx ON sales_orders(tenant_id, approval_status) WHERE approval_status='pending';
