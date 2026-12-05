-- TDS/TCS withholding rules and transaction-level withholding.

CREATE TABLE tax_withholding_rules (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  kind        VARCHAR(10) NOT NULL CHECK (kind IN ('tds','tcs')),
  section     VARCHAR(20) NOT NULL,
  name        VARCHAR(160) NOT NULL,
  rate        NUMERIC(9,4) NOT NULL DEFAULT 0 CHECK (rate >= 0 AND rate <= 100),
  threshold   NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (threshold >= 0),
  enabled     BOOLEAN NOT NULL DEFAULT TRUE,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, kind, section)
);

ALTER TABLE sales_invoices
  ADD COLUMN tcs_section VARCHAR(20),
  ADD COLUMN tcs_rate NUMERIC(9,4) NOT NULL DEFAULT 0,
  ADD COLUMN tcs_amount NUMERIC(19,4) NOT NULL DEFAULT 0;

ALTER TABLE supplier_bills
  ADD COLUMN tds_section VARCHAR(20),
  ADD COLUMN tds_rate NUMERIC(9,4) NOT NULL DEFAULT 0,
  ADD COLUMN tds_amount NUMERIC(19,4) NOT NULL DEFAULT 0;
