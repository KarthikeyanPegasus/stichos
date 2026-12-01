-- Sales order revisions and variant combination uniqueness.

ALTER TABLE sales_orders ADD COLUMN revision INT NOT NULL DEFAULT 1;

CREATE TABLE sales_order_revisions (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  order_id         UUID NOT NULL,
  revision_number  INT NOT NULL,
  reason           TEXT NOT NULL,
  changed_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  changed_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  before_json      JSONB NOT NULL,
  after_json       JSONB NOT NULL,
  impact_json      JSONB NOT NULL DEFAULT '{}'::jsonb,
  UNIQUE (tenant_id, order_id, revision_number),
  FOREIGN KEY (tenant_id, order_id) REFERENCES sales_orders(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX sales_order_revisions_order_idx ON sales_order_revisions(tenant_id, order_id, revision_number DESC);

CREATE UNIQUE INDEX product_variants_combination_idx ON product_variants
  (tenant_id, product_id, COALESCE(size,''), COALESCE(color,''));
