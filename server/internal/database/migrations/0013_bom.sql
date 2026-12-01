-- Bill of materials and material requirement planning.

CREATE TABLE bom_headers (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  product_id     UUID NOT NULL,
  revision       INT NOT NULL DEFAULT 1,
  status         VARCHAR(20) NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','released','archived')),
  effective_from DATE,
  effective_to   DATE,
  yield_quantity NUMERIC(20,6) NOT NULL DEFAULT 1 CHECK (yield_quantity > 0),
  notes          TEXT,
  created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, product_id, revision),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, product_id) REFERENCES products(tenant_id, id)
);

CREATE TABLE bom_lines (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  bom_id        UUID NOT NULL,
  material_id   UUID NOT NULL,
  quantity_per_yield NUMERIC(20,6) NOT NULL CHECK (quantity_per_yield > 0),
  unit_id       UUID,
  waste_percent NUMERIC(9,4) NOT NULL DEFAULT 0 CHECK (waste_percent >= 0 AND waste_percent <= 100),
  notes         TEXT,
  sort_order    INT NOT NULL DEFAULT 0,
  FOREIGN KEY (tenant_id, bom_id) REFERENCES bom_headers(tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, material_id) REFERENCES materials(tenant_id, id)
);
CREATE INDEX bom_lines_bom_idx ON bom_lines(tenant_id, bom_id, sort_order);
