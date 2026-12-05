-- RFQs, lines, supplier quotes and quote comparison.

CREATE TABLE rfqs (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  rfq_number        VARCHAR(40) NOT NULL,
  title             VARCHAR(200) NOT NULL,
  requisition_id    UUID,
  due_date          DATE NOT NULL,
  status            VARCHAR(20) NOT NULL DEFAULT 'draft'
                    CHECK (status IN ('draft','sent','closed','awarded','cancelled')),
  notes             TEXT,
  awarded_quote_id  UUID,
  purchase_order_id UUID,
  created_by        UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, rfq_number)
);
CREATE INDEX rfqs_tenant_status_idx ON rfqs(tenant_id, status, due_date);

CREATE TABLE rfq_lines (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  rfq_id        UUID NOT NULL REFERENCES rfqs(id) ON DELETE CASCADE,
  material_id   UUID NOT NULL,
  description   VARCHAR(500) NOT NULL,
  quantity      NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  unit          VARCHAR(20) NOT NULL DEFAULT 'pcs',
  target_price  NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (target_price >= 0),
  notes         TEXT
);
CREATE INDEX rfq_lines_rfq_idx ON rfq_lines(tenant_id, rfq_id);

CREATE TABLE rfq_quotes (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  rfq_id          UUID NOT NULL REFERENCES rfqs(id) ON DELETE CASCADE,
  supplier_id     UUID NOT NULL,
  quote_date      DATE NOT NULL DEFAULT CURRENT_DATE,
  valid_until     DATE,
  currency        CHAR(3) NOT NULL DEFAULT 'INR',
  lead_time_days  INT NOT NULL DEFAULT 0 CHECK (lead_time_days >= 0),
  payment_terms   VARCHAR(200) NOT NULL DEFAULT '',
  status          VARCHAR(20) NOT NULL DEFAULT 'received' CHECK (status IN ('received','awarded','rejected')),
  notes           TEXT,
  created_by      UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers(tenant_id, id)
);
CREATE INDEX rfq_quotes_rfq_idx ON rfq_quotes(tenant_id, rfq_id);

CREATE TABLE rfq_quote_lines (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  quote_id     UUID NOT NULL REFERENCES rfq_quotes(id) ON DELETE CASCADE,
  rfq_line_id  UUID NOT NULL REFERENCES rfq_lines(id) ON DELETE CASCADE,
  unit_rate    NUMERIC(19,4) NOT NULL CHECK (unit_rate >= 0),
  tax_rate     NUMERIC(9,4) NOT NULL DEFAULT 0 CHECK (tax_rate >= 0 AND tax_rate <= 100),
  lead_time_days INT NOT NULL DEFAULT 0 CHECK (lead_time_days >= 0),
  notes        TEXT,
  UNIQUE (tenant_id, quote_id, rfq_line_id)
);
