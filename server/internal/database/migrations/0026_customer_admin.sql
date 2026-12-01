-- Customer archive/merge traceability and customer-specific pricing.

ALTER TABLE customers
  ADD COLUMN archived_at TIMESTAMPTZ,
  ADD COLUMN archived_reason TEXT,
  ADD COLUMN merged_into_customer_id UUID;

CREATE TABLE customer_prices (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  customer_id    UUID NOT NULL,
  product_id     UUID NOT NULL,
  price          NUMERIC(19,4) NOT NULL CHECK (price >= 0),
  currency       CHAR(3) NOT NULL DEFAULT 'INR',
  min_quantity   NUMERIC(20,6) NOT NULL DEFAULT 1 CHECK (min_quantity > 0),
  effective_from DATE,
  effective_to   DATE,
  created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, customer_id, product_id, min_quantity),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, product_id) REFERENCES products(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX customer_prices_customer_idx ON customer_prices(tenant_id, customer_id);
CREATE TRIGGER customer_prices_set_updated_at BEFORE UPDATE ON customer_prices
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();
