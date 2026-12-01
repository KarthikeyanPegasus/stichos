-- Quality control, defects/rework and customer returns.

CREATE TABLE qc_templates (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code       VARCHAR(40) NOT NULL,
  name       VARCHAR(160) NOT NULL,
  stage_name VARCHAR(80),
  status     VARCHAR(20) NOT NULL DEFAULT 'active',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code)
);

CREATE TABLE qc_template_items (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  template_id UUID NOT NULL REFERENCES qc_templates(id) ON DELETE CASCADE,
  label       VARCHAR(200) NOT NULL,
  item_type   VARCHAR(20) NOT NULL DEFAULT 'pass_fail' CHECK (item_type IN ('pass_fail','numeric','text','photo')),
  required    BOOLEAN NOT NULL DEFAULT TRUE,
  sequence    INT NOT NULL DEFAULT 0
);

CREATE TABLE qc_inspections (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  inspection_number  VARCHAR(40) NOT NULL,
  template_id        UUID,
  work_order_id      UUID,
  sales_order_id     UUID,
  inspection_date    DATE NOT NULL,
  inspected_quantity NUMERIC(20,6) NOT NULL CHECK (inspected_quantity > 0),
  passed_quantity    NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (passed_quantity >= 0),
  failed_quantity    NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (failed_quantity >= 0),
  result             VARCHAR(20) NOT NULL DEFAULT 'pass' CHECK (result IN ('pass','fail','hold')),
  inspector          VARCHAR(160),
  notes              TEXT,
  created_by         UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, inspection_number)
);
CREATE INDEX qc_inspections_tenant_date_idx ON qc_inspections(tenant_id, inspection_date DESC);

CREATE TABLE qc_inspection_results (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  inspection_id UUID NOT NULL REFERENCES qc_inspections(id) ON DELETE CASCADE,
  label         VARCHAR(200) NOT NULL,
  value         TEXT,
  passed        BOOLEAN NOT NULL DEFAULT TRUE,
  notes         TEXT
);

CREATE TABLE defects (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  inspection_id UUID,
  work_order_id UUID,
  code          VARCHAR(40) NOT NULL,
  description   VARCHAR(300) NOT NULL,
  severity      VARCHAR(20) NOT NULL DEFAULT 'minor' CHECK (severity IN ('minor','major','critical')),
  quantity      NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  disposition   VARCHAR(20) NOT NULL DEFAULT 'rework' CHECK (disposition IN ('rework','scrap','hold','accept')),
  notes         TEXT,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE rework_orders (
  id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id            UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  rework_number        VARCHAR(40) NOT NULL,
  defect_id            UUID,
  work_order_id        UUID,
  quantity             NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  assigned_to          UUID,
  status               VARCHAR(30) NOT NULL DEFAULT 'open'
                       CHECK (status IN ('open','assigned','in_progress','awaiting_inspection','accepted','closed','cancelled')),
  due_date             DATE,
  accepted_quantity    NUMERIC(20,6) NOT NULL DEFAULT 0,
  scrap_quantity       NUMERIC(20,6) NOT NULL DEFAULT 0,
  notes                TEXT,
  created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, rework_number)
);

CREATE TABLE customer_returns (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  return_number VARCHAR(40) NOT NULL,
  customer_id   UUID NOT NULL,
  sales_order_id UUID,
  return_date   DATE NOT NULL,
  reason        VARCHAR(300) NOT NULL,
  status        VARCHAR(20) NOT NULL DEFAULT 'requested'
                CHECK (status IN ('requested','received','inspected','approved','posted','rejected')),
  notes         TEXT,
  created_by    UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, return_number),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id)
);

CREATE TABLE customer_return_lines (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  return_id     UUID NOT NULL REFERENCES customer_returns(id) ON DELETE CASCADE,
  description   VARCHAR(500) NOT NULL,
  quantity      NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  disposition   VARCHAR(20) NOT NULL DEFAULT 'restock' CHECK (disposition IN ('restock','rework','scrap')),
  location_id   UUID,
  notes         TEXT
);
