-- Exchange rates and base-currency amounts for FX gain/loss.

CREATE TABLE exchange_rates (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  quote_currency CHAR(3) NOT NULL,
  rate           NUMERIC(19,6) NOT NULL CHECK (rate > 0),
  effective_date DATE NOT NULL DEFAULT CURRENT_DATE,
  source         VARCHAR(80) NOT NULL DEFAULT 'manual',
  created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, quote_currency, effective_date)
);
CREATE INDEX exchange_rates_tenant_idx ON exchange_rates(tenant_id, quote_currency, effective_date DESC);

ALTER TABLE sales_invoices
  ADD COLUMN fx_rate NUMERIC(19,6) NOT NULL DEFAULT 1,
  ADD COLUMN base_amount NUMERIC(19,4) NOT NULL DEFAULT 0;

ALTER TABLE customer_receipts
  ADD COLUMN fx_rate NUMERIC(19,6) NOT NULL DEFAULT 1,
  ADD COLUMN base_amount NUMERIC(19,4) NOT NULL DEFAULT 0;

UPDATE sales_invoices SET base_amount = grand_total, fx_rate = 1 WHERE base_amount = 0;
UPDATE customer_receipts SET base_amount = amount, fx_rate = 1 WHERE base_amount = 0;
