-- Line/order discounts, discount schemes, freight and configurable rounding.

ALTER TABLE sales_order_lines
  ADD COLUMN discount_percent NUMERIC(9,4) NOT NULL DEFAULT 0
    CHECK (discount_percent >= 0 AND discount_percent <= 100),
  ADD COLUMN discount_amount NUMERIC(19,4) NOT NULL DEFAULT 0;

ALTER TABLE sales_invoice_lines
  ADD COLUMN discount_percent NUMERIC(9,4) NOT NULL DEFAULT 0
    CHECK (discount_percent >= 0 AND discount_percent <= 100),
  ADD COLUMN discount_amount NUMERIC(19,4) NOT NULL DEFAULT 0;

ALTER TABLE sales_orders
  ADD COLUMN discount_total NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN order_discount_percent NUMERIC(9,4) NOT NULL DEFAULT 0
    CHECK (order_discount_percent >= 0 AND order_discount_percent <= 100),
  ADD COLUMN scheme_code VARCHAR(40),
  ADD COLUMN scheme_discount NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN freight_total NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (freight_total >= 0),
  ADD COLUMN rounding_mode VARCHAR(10) NOT NULL DEFAULT 'none'
    CHECK (rounding_mode IN ('none','nearest','up','down')),
  ADD COLUMN round_off NUMERIC(19,4) NOT NULL DEFAULT 0;

ALTER TABLE sales_invoices
  ADD COLUMN discount_total NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN order_discount_percent NUMERIC(9,4) NOT NULL DEFAULT 0
    CHECK (order_discount_percent >= 0 AND order_discount_percent <= 100),
  ADD COLUMN scheme_code VARCHAR(40),
  ADD COLUMN scheme_discount NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN freight_total NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (freight_total >= 0),
  ADD COLUMN rounding_mode VARCHAR(10) NOT NULL DEFAULT 'nearest'
    CHECK (rounding_mode IN ('none','nearest','up','down'));

CREATE TABLE discount_schemes (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code           VARCHAR(40) NOT NULL,
  name           VARCHAR(120) NOT NULL,
  discount_type  VARCHAR(10) NOT NULL DEFAULT 'percent'
                 CHECK (discount_type IN ('percent','fixed')),
  discount_value NUMERIC(19,4) NOT NULL CHECK (discount_value >= 0),
  min_subtotal   NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (min_subtotal >= 0),
  active         BOOLEAN NOT NULL DEFAULT TRUE,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code)
);
CREATE INDEX discount_schemes_tenant_active_idx ON discount_schemes(tenant_id, active);
