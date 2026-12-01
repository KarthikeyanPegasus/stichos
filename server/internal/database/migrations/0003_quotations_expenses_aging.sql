-- Quotations, expenses and receivables ageing support.

CREATE TABLE quotations (
  id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id           UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  quote_number        VARCHAR(40) NOT NULL,
  customer_id         UUID NOT NULL,
  quote_date          DATE NOT NULL,
  valid_until         DATE NOT NULL,
  status              VARCHAR(20) NOT NULL DEFAULT 'draft'
                      CHECK (status IN ('draft','sent','accepted','rejected','expired','converted','cancelled')),
  currency            CHAR(3) NOT NULL DEFAULT 'INR',
  subtotal            NUMERIC(19,4) NOT NULL DEFAULT 0,
  tax_total           NUMERIC(19,4) NOT NULL DEFAULT 0,
  grand_total         NUMERIC(19,4) NOT NULL DEFAULT 0,
  notes               TEXT,
  converted_order_id  UUID,
  created_by          UUID REFERENCES users(id) ON DELETE SET NULL,
  version             INT NOT NULL DEFAULT 1,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, quote_number),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id),
  FOREIGN KEY (tenant_id, converted_order_id) REFERENCES sales_orders(tenant_id, id)
);
CREATE INDEX quotations_tenant_status_idx ON quotations(tenant_id, status);
CREATE INDEX quotations_tenant_valid_idx ON quotations(tenant_id, valid_until);
CREATE TRIGGER quotations_set_updated_at BEFORE UPDATE ON quotations
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE quotation_lines (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  quotation_id  UUID NOT NULL,
  description   VARCHAR(500) NOT NULL,
  quantity      NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  unit          VARCHAR(20) NOT NULL DEFAULT 'pcs',
  unit_rate     NUMERIC(19,4) NOT NULL CHECK (unit_rate >= 0),
  tax_rate      NUMERIC(9,4) NOT NULL DEFAULT 0 CHECK (tax_rate >= 0 AND tax_rate <= 100),
  line_subtotal NUMERIC(19,4) NOT NULL,
  tax_amount    NUMERIC(19,4) NOT NULL,
  line_total    NUMERIC(19,4) NOT NULL,
  sort_order    INT NOT NULL DEFAULT 0,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, quotation_id) REFERENCES quotations(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX quotation_lines_quote_idx ON quotation_lines(tenant_id, quotation_id, sort_order);

CREATE TABLE expenses (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  expense_number  VARCHAR(40) NOT NULL,
  expense_date    DATE NOT NULL,
  category        VARCHAR(80) NOT NULL,
  vendor          VARCHAR(200),
  description     VARCHAR(500) NOT NULL,
  amount          NUMERIC(19,4) NOT NULL CHECK (amount > 0),
  tax_amount      NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (tax_amount >= 0),
  payment_method  VARCHAR(30) NOT NULL DEFAULT 'cash'
                  CHECK (payment_method IN ('cash','upi','bank_transfer','cheque','card','other')),
  reference       VARCHAR(160),
  status          VARCHAR(20) NOT NULL DEFAULT 'submitted'
                  CHECK (status IN ('submitted','approved','posted','rejected')),
  notes           TEXT,
  created_by      UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_at     TIMESTAMPTZ,
  posted_at       TIMESTAMPTZ,
  version         INT NOT NULL DEFAULT 1,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, expense_number)
);
CREATE INDEX expenses_tenant_date_idx ON expenses(tenant_id, expense_date DESC);
CREATE INDEX expenses_tenant_status_idx ON expenses(tenant_id, status);
CREATE TRIGGER expenses_set_updated_at BEFORE UPDATE ON expenses
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();
