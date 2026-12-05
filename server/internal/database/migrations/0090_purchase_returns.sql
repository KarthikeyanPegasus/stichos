-- Purchase returns and supplier debit notes.

ALTER TABLE supplier_bills ADD COLUMN credit_total NUMERIC(19,4) NOT NULL DEFAULT 0;

CREATE TABLE purchase_returns (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  return_number  VARCHAR(40) NOT NULL,
  supplier_id    UUID NOT NULL,
  grn_id         UUID,
  return_date    DATE NOT NULL,
  status         VARCHAR(20) NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','cancelled')),
  reason         TEXT NOT NULL DEFAULT '',
  subtotal       NUMERIC(19,4) NOT NULL DEFAULT 0,
  tax_total      NUMERIC(19,4) NOT NULL DEFAULT 0,
  grand_total    NUMERIC(19,4) NOT NULL DEFAULT 0,
  notes          TEXT,
  created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  posted_by      UUID REFERENCES users(id) ON DELETE SET NULL,
  posted_at      TIMESTAMPTZ,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, return_number),
  FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers(tenant_id, id),
  FOREIGN KEY (tenant_id, grn_id) REFERENCES goods_receipts(tenant_id, id)
);
CREATE INDEX purchase_returns_tenant_idx ON purchase_returns(tenant_id, return_date DESC);

CREATE TABLE purchase_return_lines (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  return_id     UUID NOT NULL REFERENCES purchase_returns(id) ON DELETE CASCADE,
  material_id   UUID NOT NULL,
  grn_line_id   UUID,
  location_id   UUID NOT NULL,
  lot_id        UUID,
  quantity      NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  unit_cost     NUMERIC(19,4) NOT NULL CHECK (unit_cost >= 0),
  tax_rate      NUMERIC(9,4) NOT NULL DEFAULT 0 CHECK (tax_rate >= 0 AND tax_rate <= 100),
  line_subtotal NUMERIC(19,4) NOT NULL,
  tax_amount    NUMERIC(19,4) NOT NULL,
  line_total    NUMERIC(19,4) NOT NULL,
  FOREIGN KEY (tenant_id, material_id) REFERENCES materials(tenant_id, id)
);
CREATE INDEX purchase_return_lines_return_idx ON purchase_return_lines(tenant_id, return_id);

CREATE TABLE supplier_debit_notes (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  supplier_id    UUID NOT NULL,
  return_id      UUID REFERENCES purchase_returns(id) ON DELETE SET NULL,
  note_number    VARCHAR(40) NOT NULL,
  note_date      DATE NOT NULL,
  amount         NUMERIC(19,4) NOT NULL CHECK (amount > 0),
  status         VARCHAR(20) NOT NULL DEFAULT 'open' CHECK (status IN ('open','applied','void')),
  applied_bill_id UUID,
  applied_at     TIMESTAMPTZ,
  notes          TEXT,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, note_number),
  FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers(tenant_id, id),
  FOREIGN KEY (applied_bill_id) REFERENCES supplier_bills(id) ON DELETE SET NULL
);
CREATE INDEX supplier_debit_notes_tenant_idx ON supplier_debit_notes(tenant_id, note_date DESC);
