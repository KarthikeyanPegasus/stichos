-- Configurable purchase-order approval matrix and approval steps.

CREATE TABLE purchase_approval_rules (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name           VARCHAR(120) NOT NULL,
  min_amount     NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (min_amount >= 0),
  max_amount     NUMERIC(19,4),
  min_approvals  INT NOT NULL DEFAULT 1 CHECK (min_approvals BETWEEN 1 AND 5),
  active         BOOLEAN NOT NULL DEFAULT TRUE,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, name)
);

CREATE TABLE purchase_order_approvals (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  purchase_order_id UUID NOT NULL,
  step        INT NOT NULL,
  status      VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected')),
  decided_by  UUID REFERENCES users(id) ON DELETE SET NULL,
  reason      TEXT,
  decided_at  TIMESTAMPTZ,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, purchase_order_id, step),
  FOREIGN KEY (tenant_id, purchase_order_id) REFERENCES purchase_orders(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX purchase_order_approvals_po_idx ON purchase_order_approvals(tenant_id, purchase_order_id, step);
