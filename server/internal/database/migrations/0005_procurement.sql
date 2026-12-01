-- Suppliers, purchase orders and goods receipts.

CREATE TABLE suppliers (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code               VARCHAR(40) NOT NULL,
  name               VARCHAR(200) NOT NULL,
  phone              VARCHAR(32),
  email              CITEXT,
  gstin              VARCHAR(15),
  address_json       JSONB NOT NULL DEFAULT '{}'::jsonb,
  payment_terms_days INT NOT NULL DEFAULT 0,
  default_currency   CHAR(3) NOT NULL DEFAULT 'INR',
  notes              TEXT,
  status             VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  created_by         UUID REFERENCES users(id) ON DELETE SET NULL,
  version            INT NOT NULL DEFAULT 1,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code),
  UNIQUE (tenant_id, id)
);
CREATE INDEX suppliers_tenant_name_idx ON suppliers(tenant_id, name);
CREATE TRIGGER suppliers_set_updated_at BEFORE UPDATE ON suppliers
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE purchase_orders (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  po_number      VARCHAR(40) NOT NULL,
  supplier_id    UUID NOT NULL,
  order_date     DATE NOT NULL,
  expected_date  DATE NOT NULL,
  status         VARCHAR(24) NOT NULL DEFAULT 'draft'
                 CHECK (status IN ('draft','pending_approval','approved','sent','partially_received','received','closed','cancelled')),
  currency       CHAR(3) NOT NULL DEFAULT 'INR',
  subtotal       NUMERIC(19,4) NOT NULL DEFAULT 0,
  tax_total      NUMERIC(19,4) NOT NULL DEFAULT 0,
  grand_total    NUMERIC(19,4) NOT NULL DEFAULT 0,
  terms          TEXT,
  notes          TEXT,
  created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_by    UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_at    TIMESTAMPTZ,
  version        INT NOT NULL DEFAULT 1,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, po_number),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers(tenant_id, id)
);
CREATE INDEX purchase_orders_tenant_status_idx ON purchase_orders(tenant_id, status);
CREATE TRIGGER purchase_orders_set_updated_at BEFORE UPDATE ON purchase_orders
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE purchase_order_lines (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  purchase_order_id UUID NOT NULL,
  material_id      UUID NOT NULL,
  description      VARCHAR(500) NOT NULL,
  quantity         NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  received_quantity NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (received_quantity >= 0),
  unit_id          UUID,
  unit_rate        NUMERIC(19,4) NOT NULL CHECK (unit_rate >= 0),
  tax_rate         NUMERIC(9,4) NOT NULL DEFAULT 0 CHECK (tax_rate >= 0 AND tax_rate <= 100),
  line_subtotal    NUMERIC(19,4) NOT NULL,
  tax_amount       NUMERIC(19,4) NOT NULL,
  line_total       NUMERIC(19,4) NOT NULL,
  sort_order       INT NOT NULL DEFAULT 0,
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, purchase_order_id) REFERENCES purchase_orders(tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, material_id) REFERENCES materials(tenant_id, id)
);
CREATE INDEX purchase_order_lines_po_idx ON purchase_order_lines(tenant_id, purchase_order_id, sort_order);

CREATE TABLE goods_receipts (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  grn_number        VARCHAR(40) NOT NULL,
  purchase_order_id UUID NOT NULL,
  supplier_id       UUID NOT NULL,
  received_date     DATE NOT NULL,
  status            VARCHAR(20) NOT NULL DEFAULT 'draft'
                    CHECK (status IN ('draft','inspected','posted','rejected','cancelled')),
  supplier_invoice_ref VARCHAR(160),
  challan_ref       VARCHAR(160),
  notes             TEXT,
  created_by        UUID REFERENCES users(id) ON DELETE SET NULL,
  posted_by         UUID REFERENCES users(id) ON DELETE SET NULL,
  posted_at         TIMESTAMPTZ,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, grn_number),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, purchase_order_id) REFERENCES purchase_orders(tenant_id, id),
  FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers(tenant_id, id)
);
CREATE INDEX goods_receipts_tenant_date_idx ON goods_receipts(tenant_id, received_date DESC);

CREATE TABLE goods_receipt_lines (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  goods_receipt_id  UUID NOT NULL,
  purchase_order_line_id UUID NOT NULL,
  material_id       UUID NOT NULL,
  lot_id            UUID,
  location_id       UUID NOT NULL,
  received_quantity NUMERIC(20,6) NOT NULL CHECK (received_quantity > 0),
  accepted_quantity NUMERIC(20,6) NOT NULL CHECK (accepted_quantity >= 0),
  rejected_quantity NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (rejected_quantity >= 0),
  unit_id           UUID,
  unit_cost         NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (unit_cost >= 0),
  FOREIGN KEY (tenant_id, goods_receipt_id) REFERENCES goods_receipts(tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, purchase_order_line_id) REFERENCES purchase_order_lines(tenant_id, id),
  FOREIGN KEY (tenant_id, material_id) REFERENCES materials(tenant_id, id)
);
CREATE INDEX goods_receipt_lines_grn_idx ON goods_receipt_lines(tenant_id, goods_receipt_id);

CREATE TABLE supplier_bills (
  id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id            UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  bill_number          VARCHAR(80) NOT NULL,
  supplier_id          UUID NOT NULL,
  purchase_order_id    UUID,
  goods_receipt_id     UUID,
  bill_date            DATE NOT NULL,
  due_date             DATE NOT NULL,
  status               VARCHAR(20) NOT NULL DEFAULT 'draft'
                       CHECK (status IN ('draft','approved','partially_paid','paid','void')),
  currency             CHAR(3) NOT NULL DEFAULT 'INR',
  subtotal             NUMERIC(19,4) NOT NULL DEFAULT 0,
  tax_total            NUMERIC(19,4) NOT NULL DEFAULT 0,
  grand_total          NUMERIC(19,4) NOT NULL DEFAULT 0,
  amount_paid          NUMERIC(19,4) NOT NULL DEFAULT 0,
  notes                TEXT,
  created_by           UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, supplier_id, bill_number),
  FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers(tenant_id, id),
  FOREIGN KEY (tenant_id, purchase_order_id) REFERENCES purchase_orders(tenant_id, id),
  FOREIGN KEY (tenant_id, goods_receipt_id) REFERENCES goods_receipts(tenant_id, id)
);

CREATE TABLE supplier_bill_lines (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  supplier_bill_id UUID NOT NULL REFERENCES supplier_bills(id) ON DELETE CASCADE,
  description      VARCHAR(500) NOT NULL,
  quantity         NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  unit_rate        NUMERIC(19,4) NOT NULL CHECK (unit_rate >= 0),
  tax_rate         NUMERIC(9,4) NOT NULL DEFAULT 0,
  line_total       NUMERIC(19,4) NOT NULL
);
