-- Preferred material suppliers and reorder generation tracking.

CREATE TABLE material_suppliers (
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  material_id     UUID NOT NULL,
  supplier_id     UUID NOT NULL,
  is_preferred    BOOLEAN NOT NULL DEFAULT FALSE,
  auto_reorder    BOOLEAN NOT NULL DEFAULT TRUE,
  lead_time_days  INT NOT NULL DEFAULT 7 CHECK (lead_time_days >= 0),
  last_unit_cost  NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (last_unit_cost >= 0),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, material_id, supplier_id),
  FOREIGN KEY (tenant_id, material_id) REFERENCES materials(tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX material_suppliers_preferred_idx ON material_suppliers(tenant_id, material_id) WHERE is_preferred;

CREATE TABLE reorder_actions (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  material_id       UUID NOT NULL,
  purchase_order_id UUID NOT NULL,
  status            VARCHAR(20) NOT NULL DEFAULT 'open' CHECK (status IN ('open','dismissed')),
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, material_id, purchase_order_id),
  FOREIGN KEY (tenant_id, material_id) REFERENCES materials(tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, purchase_order_id) REFERENCES purchase_orders(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX reorder_actions_material_idx ON reorder_actions(tenant_id, material_id, created_at DESC);
