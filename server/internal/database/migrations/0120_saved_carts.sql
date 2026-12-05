-- Saved buyer carts and draft orders in the central portal.

CREATE TABLE customer_carts (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  customer_id UUID NOT NULL,
  account_id  UUID NOT NULL REFERENCES customer_accounts(id) ON DELETE CASCADE,
  name        VARCHAR(120) NOT NULL DEFAULT 'Saved cart',
  currency    CHAR(3) NOT NULL DEFAULT 'INR',
  status      VARCHAR(20) NOT NULL DEFAULT 'active'
              CHECK (status IN ('active','ordered','abandoned')),
  notes       TEXT,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX customer_carts_account_idx ON customer_carts(account_id, updated_at DESC);

CREATE TABLE customer_cart_lines (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  cart_id     UUID NOT NULL REFERENCES customer_carts(id) ON DELETE CASCADE,
  product_id  UUID REFERENCES products(id) ON DELETE SET NULL,
  description VARCHAR(500) NOT NULL,
  quantity    NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  unit        VARCHAR(20) NOT NULL DEFAULT 'pcs',
  unit_price  NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (unit_price >= 0),
  tax_rate    NUMERIC(9,4) NOT NULL DEFAULT 0 CHECK (tax_rate >= 0 AND tax_rate <= 100),
  sort_order  INT NOT NULL DEFAULT 0,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX customer_cart_lines_cart_idx ON customer_cart_lines(cart_id, sort_order);
