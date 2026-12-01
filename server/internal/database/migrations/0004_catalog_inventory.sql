-- Product/material catalogue, units, warehouses, stock ledger and reservations.

CREATE TABLE units_of_measure (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code       VARCHAR(20) NOT NULL,
  name       VARCHAR(80) NOT NULL,
  dimension  VARCHAR(30) NOT NULL DEFAULT 'count',
  is_base    BOOLEAN NOT NULL DEFAULT TRUE,
  precision  INT NOT NULL DEFAULT 3,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code)
);
CREATE TRIGGER units_of_measure_set_updated_at BEFORE UPDATE ON units_of_measure
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE unit_conversions (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  from_unit_id UUID NOT NULL REFERENCES units_of_measure(id) ON DELETE CASCADE,
  to_unit_id   UUID NOT NULL REFERENCES units_of_measure(id) ON DELETE CASCADE,
  factor       NUMERIC(20,10) NOT NULL CHECK (factor > 0),
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, from_unit_id, to_unit_id)
);

CREATE TABLE product_categories (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code       VARCHAR(40) NOT NULL,
  name       VARCHAR(120) NOT NULL,
  parent_id  UUID,
  status     VARCHAR(20) NOT NULL DEFAULT 'active',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code)
);

CREATE TABLE material_categories (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code       VARCHAR(40) NOT NULL,
  name       VARCHAR(120) NOT NULL,
  parent_id  UUID,
  status     VARCHAR(20) NOT NULL DEFAULT 'active',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code)
);

CREATE TABLE products (
  id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id           UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  sku                 VARCHAR(60) NOT NULL,
  name                VARCHAR(200) NOT NULL,
  category_id         UUID REFERENCES product_categories(id) ON DELETE SET NULL,
  product_type        VARCHAR(20) NOT NULL DEFAULT 'goods' CHECK (product_type IN ('goods','service')),
  description         TEXT,
  base_unit_id        UUID REFERENCES units_of_measure(id) ON DELETE SET NULL,
  status              VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  default_sale_rate   NUMERIC(19,4),
  default_tax_rate    NUMERIC(9,4) NOT NULL DEFAULT 0 CHECK (default_tax_rate >= 0 AND default_tax_rate <= 100),
  attributes          JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_by          UUID REFERENCES users(id) ON DELETE SET NULL,
  version             INT NOT NULL DEFAULT 1,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, sku),
  UNIQUE (tenant_id, id)
);
CREATE INDEX products_tenant_category_idx ON products(tenant_id, category_id);
CREATE TRIGGER products_set_updated_at BEFORE UPDATE ON products
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE product_variants (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  product_id   UUID NOT NULL,
  variant_code VARCHAR(60) NOT NULL,
  size         VARCHAR(40),
  color        VARCHAR(60),
  attributes   JSONB NOT NULL DEFAULT '{}'::jsonb,
  barcode      VARCHAR(80),
  status       VARCHAR(20) NOT NULL DEFAULT 'active',
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, variant_code),
  FOREIGN KEY (tenant_id, product_id) REFERENCES products(tenant_id, id) ON DELETE CASCADE
);

CREATE TABLE materials (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code               VARCHAR(60) NOT NULL,
  name               VARCHAR(200) NOT NULL,
  category_id        UUID REFERENCES material_categories(id) ON DELETE SET NULL,
  base_unit_id       UUID REFERENCES units_of_measure(id) ON DELETE SET NULL,
  tracking_mode      VARCHAR(20) NOT NULL DEFAULT 'none' CHECK (tracking_mode IN ('none','lot')),
  reorder_level      NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (reorder_level >= 0),
  reorder_quantity   NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (reorder_quantity >= 0),
  standard_cost      NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (standard_cost >= 0),
  status             VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  attributes         JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_by         UUID REFERENCES users(id) ON DELETE SET NULL,
  version            INT NOT NULL DEFAULT 1,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code),
  UNIQUE (tenant_id, id)
);
CREATE INDEX materials_tenant_name_idx ON materials(tenant_id, name);
CREATE TRIGGER materials_set_updated_at BEFORE UPDATE ON materials
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE warehouses (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code        VARCHAR(40) NOT NULL,
  name        VARCHAR(160) NOT NULL,
  location_id UUID REFERENCES tenant_locations(id) ON DELETE SET NULL,
  status      VARCHAR(20) NOT NULL DEFAULT 'active',
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code),
  UNIQUE (tenant_id, id)
);

CREATE TABLE storage_locations (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  warehouse_id UUID NOT NULL,
  code         VARCHAR(40) NOT NULL,
  name         VARCHAR(120) NOT NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, warehouse_id, code),
  FOREIGN KEY (tenant_id, warehouse_id) REFERENCES warehouses(tenant_id, id) ON DELETE CASCADE
);

CREATE TABLE material_lots (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  material_id   UUID NOT NULL,
  lot_number    VARCHAR(80) NOT NULL,
  received_date DATE,
  expiry_date   DATE,
  quality_status VARCHAR(20) NOT NULL DEFAULT 'good',
  attributes    JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, material_id, lot_number),
  FOREIGN KEY (tenant_id, material_id) REFERENCES materials(tenant_id, id) ON DELETE CASCADE
);

CREATE TABLE inventory_transactions (
  id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id            UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  transaction_number   VARCHAR(40) NOT NULL,
  transaction_type     VARCHAR(40) NOT NULL
                       CHECK (transaction_type IN ('opening','receipt','issue','return','transfer','adjustment',
                                                   'production_consumption','production_return','dispatch','customer_return','stock_count')),
  status               VARCHAR(20) NOT NULL DEFAULT 'posted' CHECK (status IN ('draft','posted','reversed')),
  transaction_date     DATE NOT NULL,
  source_document_type VARCHAR(60),
  source_document_id   UUID,
  reason_code          VARCHAR(60),
  notes                TEXT,
  posted_at            TIMESTAMPTZ,
  posted_by            UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, transaction_number)
);
CREATE INDEX inventory_transactions_tenant_date_idx ON inventory_transactions(tenant_id, transaction_date DESC);

CREATE TABLE inventory_transaction_lines (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  transaction_id UUID NOT NULL REFERENCES inventory_transactions(id) ON DELETE CASCADE,
  material_id    UUID NOT NULL,
  lot_id         UUID,
  from_location_id UUID,
  to_location_id UUID,
  quantity       NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  unit_id        UUID,
  base_quantity  NUMERIC(20,6) NOT NULL CHECK (base_quantity > 0),
  unit_cost      NUMERIC(19,4) NOT NULL DEFAULT 0,
  value          NUMERIC(19,4) NOT NULL DEFAULT 0,
  line_type      VARCHAR(40) NOT NULL,
  notes          TEXT
);
CREATE INDEX inventory_lines_tx_idx ON inventory_transaction_lines(tenant_id, transaction_id);
CREATE INDEX inventory_lines_material_idx ON inventory_transaction_lines(tenant_id, material_id);

CREATE TABLE inventory_balances (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  material_id       UUID NOT NULL,
  location_id       UUID NOT NULL,
  lot_id            UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000'::uuid,
  on_hand_quantity  NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (on_hand_quantity >= 0),
  reserved_quantity NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (reserved_quantity >= 0),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  version           INT NOT NULL DEFAULT 1,
  UNIQUE (tenant_id, material_id, location_id, lot_id),
  FOREIGN KEY (tenant_id, material_id) REFERENCES materials(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX inventory_balances_tenant_material_idx ON inventory_balances(tenant_id, material_id);

CREATE TABLE stock_reservations (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  material_id UUID NOT NULL,
  lot_id      UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000'::uuid,
  location_id UUID NOT NULL,
  source_type VARCHAR(40) NOT NULL,
  source_id   UUID,
  quantity    NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  status      VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','released','consumed')),
  reserved_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  released_at TIMESTAMPTZ,
  created_by  UUID REFERENCES users(id) ON DELETE SET NULL
);
CREATE INDEX stock_reservations_tenant_status_idx ON stock_reservations(tenant_id, material_id, status);

CREATE TABLE stock_counts (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  count_number VARCHAR(40) NOT NULL,
  location_id  UUID NOT NULL,
  status       VARCHAR(20) NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','submitted','approved','posted','cancelled')),
  notes        TEXT,
  created_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_by  UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, count_number)
);

CREATE TABLE stock_count_lines (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  count_id          UUID NOT NULL REFERENCES stock_counts(id) ON DELETE CASCADE,
  material_id       UUID NOT NULL,
  location_id       UUID NOT NULL,
  expected_quantity NUMERIC(20,6) NOT NULL DEFAULT 0,
  counted_quantity  NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (counted_quantity >= 0),
  notes             TEXT
);
CREATE INDEX stock_count_lines_count_idx ON stock_count_lines(tenant_id, count_id);
