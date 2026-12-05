-- Shopify / WooCommerce order import.

ALTER TABLE tenant_integrations DROP CONSTRAINT IF EXISTS tenant_integrations_category_check;
ALTER TABLE tenant_integrations ADD CONSTRAINT tenant_integrations_category_check
  CHECK (category IN ('payment','calendar','notification','accounting','logistics','commerce'));

CREATE TABLE commerce_order_links (
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  provider          VARCHAR(40) NOT NULL,
  external_order_id VARCHAR(160) NOT NULL,
  order_id          UUID REFERENCES sales_orders(id) ON DELETE SET NULL,
  external_number   VARCHAR(160) NOT NULL DEFAULT '',
  imported_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, provider, external_order_id)
);

CREATE TABLE commerce_import_runs (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  provider     VARCHAR(40) NOT NULL,
  imported     INT NOT NULL DEFAULT 0,
  skipped      INT NOT NULL DEFAULT 0,
  failed       INT NOT NULL DEFAULT 0,
  error_message TEXT,
  created_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at  TIMESTAMPTZ
);
CREATE INDEX commerce_import_runs_tenant_idx ON commerce_import_runs(tenant_id, created_at DESC);
