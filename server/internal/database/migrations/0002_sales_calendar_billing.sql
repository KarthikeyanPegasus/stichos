-- Sales orders, deliveries, calendar projections, invoicing and receipts.

CREATE TABLE sales_orders (
  id                     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id              UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  order_number           VARCHAR(40) NOT NULL,
  customer_id            UUID NOT NULL,
  received_date          DATE NOT NULL,
  promised_delivery_date DATE NOT NULL,
  status                 VARCHAR(30) NOT NULL DEFAULT 'confirmed'
                         CHECK (status IN ('draft','confirmed','in_production','ready_to_dispatch',
                                           'partially_delivered','delivered','cancelled','closed')),
  priority               VARCHAR(20) NOT NULL DEFAULT 'normal'
                         CHECK (priority IN ('low','normal','high','urgent')),
  currency               CHAR(3) NOT NULL DEFAULT 'INR',
  subtotal               NUMERIC(19,4) NOT NULL DEFAULT 0,
  tax_total              NUMERIC(19,4) NOT NULL DEFAULT 0,
  grand_total            NUMERIC(19,4) NOT NULL DEFAULT 0,
  notes                  TEXT,
  created_by             UUID REFERENCES users(id) ON DELETE SET NULL,
  updated_by             UUID REFERENCES users(id) ON DELETE SET NULL,
  version                INT NOT NULL DEFAULT 1,
  created_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, order_number),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id)
);
CREATE INDEX sales_orders_tenant_status_idx ON sales_orders(tenant_id, status);
CREATE INDEX sales_orders_tenant_promised_idx ON sales_orders(tenant_id, promised_delivery_date);
CREATE INDEX sales_orders_tenant_received_idx ON sales_orders(tenant_id, received_date);
CREATE INDEX sales_orders_tenant_customer_idx ON sales_orders(tenant_id, customer_id, received_date DESC);
CREATE TRIGGER sales_orders_set_updated_at BEFORE UPDATE ON sales_orders
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE sales_order_lines (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  order_id       UUID NOT NULL,
  description    VARCHAR(500) NOT NULL,
  quantity       NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  unit           VARCHAR(20) NOT NULL DEFAULT 'pcs',
  unit_rate      NUMERIC(19,4) NOT NULL CHECK (unit_rate >= 0),
  tax_rate       NUMERIC(9,4) NOT NULL DEFAULT 0 CHECK (tax_rate >= 0 AND tax_rate <= 100),
  line_subtotal  NUMERIC(19,4) NOT NULL,
  tax_amount     NUMERIC(19,4) NOT NULL,
  line_total     NUMERIC(19,4) NOT NULL,
  sort_order     INT NOT NULL DEFAULT 0,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, order_id) REFERENCES sales_orders(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX sales_order_lines_order_idx ON sales_order_lines(tenant_id, order_id, sort_order);

CREATE TABLE deliveries (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  delivery_number VARCHAR(40) NOT NULL,
  order_id        UUID NOT NULL,
  delivery_date   DATE NOT NULL,
  status          VARCHAR(20) NOT NULL DEFAULT 'planned'
                  CHECK (status IN ('planned','dispatched','delivered','cancelled')),
  carrier         VARCHAR(160),
  tracking_number VARCHAR(160),
  notes           TEXT,
  created_by      UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, delivery_number),
  FOREIGN KEY (tenant_id, order_id) REFERENCES sales_orders(tenant_id, id)
);
CREATE INDEX deliveries_tenant_date_idx ON deliveries(tenant_id, delivery_date);
CREATE INDEX deliveries_order_idx ON deliveries(tenant_id, order_id);
CREATE TRIGGER deliveries_set_updated_at BEFORE UPDATE ON deliveries
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE delivery_lines (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  delivery_id   UUID NOT NULL REFERENCES deliveries(id) ON DELETE CASCADE,
  order_line_id UUID NOT NULL,
  quantity      NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  FOREIGN KEY (tenant_id, order_line_id) REFERENCES sales_order_lines(tenant_id, id)
);
CREATE INDEX delivery_lines_delivery_idx ON delivery_lines(tenant_id, delivery_id);

CREATE TABLE sales_invoices (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  invoice_number VARCHAR(40) NOT NULL,
  customer_id    UUID NOT NULL,
  order_id       UUID,
  invoice_date   DATE NOT NULL,
  due_date       DATE NOT NULL,
  status         VARCHAR(24) NOT NULL DEFAULT 'draft'
                 CHECK (status IN ('draft','issued','partially_paid','paid','void')),
  currency       CHAR(3) NOT NULL DEFAULT 'INR',
  customer_name  VARCHAR(200) NOT NULL,
  customer_gstin VARCHAR(15),
  subtotal       NUMERIC(19,4) NOT NULL DEFAULT 0,
  tax_total      NUMERIC(19,4) NOT NULL DEFAULT 0,
  round_off      NUMERIC(19,4) NOT NULL DEFAULT 0,
  grand_total    NUMERIC(19,4) NOT NULL DEFAULT 0,
  amount_paid    NUMERIC(19,4) NOT NULL DEFAULT 0,
  notes          TEXT,
  terms          TEXT,
  issued_at      TIMESTAMPTZ,
  created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  version        INT NOT NULL DEFAULT 1,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, invoice_number),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id),
  FOREIGN KEY (tenant_id, order_id) REFERENCES sales_orders(tenant_id, id)
);
CREATE INDEX sales_invoices_tenant_status_idx ON sales_invoices(tenant_id, status);
CREATE INDEX sales_invoices_tenant_due_idx ON sales_invoices(tenant_id, due_date, status);
CREATE INDEX sales_invoices_tenant_customer_idx ON sales_invoices(tenant_id, customer_id, invoice_date DESC);
CREATE TRIGGER sales_invoices_set_updated_at BEFORE UPDATE ON sales_invoices
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE sales_invoice_lines (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  invoice_id      UUID NOT NULL,
  description     VARCHAR(500) NOT NULL,
  hsn_code        VARCHAR(20),
  quantity        NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  unit            VARCHAR(20) NOT NULL DEFAULT 'pcs',
  unit_rate       NUMERIC(19,4) NOT NULL CHECK (unit_rate >= 0),
  tax_rate        NUMERIC(9,4) NOT NULL DEFAULT 0 CHECK (tax_rate >= 0 AND tax_rate <= 100),
  taxable_amount  NUMERIC(19,4) NOT NULL,
  tax_amount      NUMERIC(19,4) NOT NULL,
  line_total      NUMERIC(19,4) NOT NULL,
  sort_order      INT NOT NULL DEFAULT 0,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, invoice_id) REFERENCES sales_invoices(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX sales_invoice_lines_invoice_idx ON sales_invoice_lines(tenant_id, invoice_id, sort_order);

CREATE TABLE customer_receipts (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  receipt_number VARCHAR(40) NOT NULL,
  customer_id    UUID NOT NULL,
  receipt_date   DATE NOT NULL,
  amount         NUMERIC(19,4) NOT NULL CHECK (amount > 0),
  method         VARCHAR(30) NOT NULL DEFAULT 'cash'
                 CHECK (method IN ('cash','upi','bank_transfer','cheque','card','other')),
  reference      VARCHAR(160),
  notes          TEXT,
  status         VARCHAR(20) NOT NULL DEFAULT 'posted'
                 CHECK (status IN ('posted','void')),
  created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, receipt_number),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id)
);
CREATE INDEX customer_receipts_tenant_customer_idx ON customer_receipts(tenant_id, customer_id, receipt_date DESC);
CREATE TRIGGER customer_receipts_set_updated_at BEFORE UPDATE ON customer_receipts
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE receipt_allocations (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  receipt_id UUID NOT NULL REFERENCES customer_receipts(id) ON DELETE CASCADE,
  invoice_id UUID NOT NULL,
  amount     NUMERIC(19,4) NOT NULL CHECK (amount > 0),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, invoice_id) REFERENCES sales_invoices(tenant_id, id)
);
CREATE INDEX receipt_allocations_receipt_idx ON receipt_allocations(tenant_id, receipt_id);
CREATE INDEX receipt_allocations_invoice_idx ON receipt_allocations(tenant_id, invoice_id);
