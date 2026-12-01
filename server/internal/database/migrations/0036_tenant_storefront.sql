-- Tenant-owned, publicly shareable storefront used by order.<domain>/<slug>.

CREATE TABLE tenant_storefronts (
  tenant_id         UUID PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
  enabled           BOOLEAN NOT NULL DEFAULT FALSE,
  ordering_enabled  BOOLEAN NOT NULL DEFAULT TRUE,
  headline          VARCHAR(160) NOT NULL DEFAULT 'Order from our mill',
  subheadline       VARCHAR(300) NOT NULL DEFAULT 'Browse the catalogue and send your order directly to our team.',
  about             TEXT,
  contact_email     CITEXT,
  contact_phone     VARCHAR(32),
  footer_note       TEXT,
  accent_color      VARCHAR(20) NOT NULL DEFAULT '#0071e3',
  background_color  VARCHAR(20) NOT NULL DEFAULT '#f5f5f7',
  surface_color     VARCHAR(20) NOT NULL DEFAULT '#ffffff',
  text_color        VARCHAR(20) NOT NULL DEFAULT '#1d1d1f',
  font_family       VARCHAR(20) NOT NULL DEFAULT 'system'
                    CHECK (font_family IN ('system', 'serif', 'rounded', 'mono')),
  corner_radius     INT NOT NULL DEFAULT 14 CHECK (corner_radius BETWEEN 0 AND 32),
  min_order_value   NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (min_order_value >= 0),
  lead_time_days    INT NOT NULL DEFAULT 7 CHECK (lead_time_days BETWEEN 0 AND 365),
  sections          JSONB NOT NULL DEFAULT '[]'::jsonb,
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TRIGGER tenant_storefronts_set_updated_at BEFORE UPDATE ON tenant_storefronts
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();
