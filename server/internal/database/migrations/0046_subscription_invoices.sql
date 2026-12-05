-- SaaS subscription invoices, renewal state and dunning.

CREATE SEQUENCE subscription_invoice_seq;

CREATE TABLE subscription_invoices (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  subscription_id UUID NOT NULL REFERENCES subscriptions(id) ON DELETE CASCADE,
  checkout_id     UUID REFERENCES subscription_checkouts(id) ON DELETE SET NULL,
  invoice_number  VARCHAR(40) NOT NULL UNIQUE,
  invoice_date    DATE NOT NULL DEFAULT CURRENT_DATE,
  period_start    TIMESTAMPTZ,
  period_end      TIMESTAMPTZ,
  description     VARCHAR(240) NOT NULL,
  subtotal        NUMERIC(19,4) NOT NULL DEFAULT 0,
  tax_total       NUMERIC(19,4) NOT NULL DEFAULT 0,
  total           NUMERIC(19,4) NOT NULL DEFAULT 0,
  currency        CHAR(3) NOT NULL DEFAULT 'INR',
  status          VARCHAR(20) NOT NULL DEFAULT 'issued'
                  CHECK (status IN ('issued','paid','void')),
  paid_at         TIMESTAMPTZ,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX subscription_invoices_tenant_idx ON subscription_invoices(tenant_id, invoice_date DESC);

ALTER TABLE subscriptions
  ADD COLUMN dunning_attempts INT NOT NULL DEFAULT 0,
  ADD COLUMN last_dunning_at TIMESTAMPTZ;
