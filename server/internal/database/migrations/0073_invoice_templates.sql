-- Multiple invoice templates with a default.

CREATE TABLE invoice_templates (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name         VARCHAR(120) NOT NULL,
  title        VARCHAR(80) NOT NULL DEFAULT 'TAX INVOICE',
  show_logo    BOOLEAN NOT NULL DEFAULT TRUE,
  show_gstin   BOOLEAN NOT NULL DEFAULT TRUE,
  show_bank    BOOLEAN NOT NULL DEFAULT TRUE,
  terms        TEXT,
  footer       TEXT,
  accent_color VARCHAR(10) NOT NULL DEFAULT '#18364F',
  is_default   BOOLEAN NOT NULL DEFAULT FALSE,
  created_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, name)
);
CREATE UNIQUE INDEX invoice_templates_default_idx ON invoice_templates(tenant_id) WHERE is_default;
CREATE INDEX invoice_templates_tenant_idx ON invoice_templates(tenant_id, created_at DESC);

ALTER TABLE sales_invoices
  ADD COLUMN template_id UUID REFERENCES invoice_templates(id) ON DELETE SET NULL;
