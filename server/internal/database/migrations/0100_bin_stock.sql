-- Warehouse bin capacity, preferred material and bin-level stock.

ALTER TABLE storage_locations
  ADD COLUMN capacity_quantity NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (capacity_quantity >= 0),
  ADD COLUMN default_material_id UUID REFERENCES materials(id) ON DELETE SET NULL;

CREATE TABLE bin_balances (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  bin_id      UUID NOT NULL REFERENCES storage_locations(id) ON DELETE CASCADE,
  material_id UUID NOT NULL,
  lot_id      UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000'::uuid,
  quantity    NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (quantity >= 0),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, bin_id, material_id, lot_id),
  FOREIGN KEY (tenant_id, material_id) REFERENCES materials(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX bin_balances_bin_idx ON bin_balances(tenant_id, bin_id);
