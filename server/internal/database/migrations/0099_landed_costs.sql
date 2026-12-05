-- Landed cost entries and allocations against goods receipt lines.

CREATE TABLE landed_cost_entries (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  goods_receipt_id  UUID NOT NULL REFERENCES goods_receipts(id) ON DELETE CASCADE,
  entry_date        DATE NOT NULL,
  cost_type         VARCHAR(30) NOT NULL DEFAULT 'freight'
                    CHECK (cost_type IN ('freight','duty','insurance','handling','other')),
  amount            NUMERIC(19,4) NOT NULL CHECK (amount > 0),
  allocation_method VARCHAR(20) NOT NULL DEFAULT 'value' CHECK (allocation_method IN ('value','quantity')),
  reference         VARCHAR(160),
  notes             TEXT,
  created_by        UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX landed_cost_entries_grn_idx ON landed_cost_entries(tenant_id, goods_receipt_id, entry_date DESC);

CREATE TABLE landed_cost_allocations (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  entry_id       UUID NOT NULL REFERENCES landed_cost_entries(id) ON DELETE CASCADE,
  goods_receipt_line_id UUID NOT NULL REFERENCES goods_receipt_lines(id) ON DELETE CASCADE,
  material_id    UUID NOT NULL,
  basis          NUMERIC(19,4) NOT NULL DEFAULT 0,
  allocated_cost NUMERIC(19,4) NOT NULL DEFAULT 0,
  UNIQUE (tenant_id, entry_id, goods_receipt_line_id)
);
CREATE INDEX landed_cost_allocations_entry_idx ON landed_cost_allocations(tenant_id, entry_id);
