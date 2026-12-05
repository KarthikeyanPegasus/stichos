-- Automatic subscription charging and payment retry.

ALTER TABLE subscription_invoices
  ADD COLUMN retry_count INT NOT NULL DEFAULT 0,
  ADD COLUMN last_attempt_at TIMESTAMPTZ,
  ADD COLUMN next_retry_at TIMESTAMPTZ;

CREATE INDEX subscription_invoices_retry_idx
  ON subscription_invoices(status, next_retry_at)
  WHERE status = 'issued';

ALTER TABLE payment_attempts
  ADD COLUMN subscription_invoice_id UUID REFERENCES subscription_invoices(id) ON DELETE SET NULL;

CREATE TABLE subscription_charge_attempts (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  subscription_id   UUID NOT NULL REFERENCES subscriptions(id) ON DELETE CASCADE,
  invoice_id        UUID NOT NULL REFERENCES subscription_invoices(id) ON DELETE CASCADE,
  attempt_number    INT NOT NULL,
  provider          VARCHAR(60),
  status            VARCHAR(30) NOT NULL DEFAULT 'failed'
                    CHECK (status IN ('failed','requires_action','paid','cancelled')),
  failure_reason    TEXT,
  provider_order_id VARCHAR(160),
  checkout_url      TEXT,
  amount            NUMERIC(19,4) NOT NULL DEFAULT 0,
  currency          CHAR(3) NOT NULL DEFAULT 'INR',
  payment_attempt_id UUID REFERENCES payment_attempts(id) ON DELETE SET NULL,
  raw               JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX subscription_charge_attempts_invoice_idx
  ON subscription_charge_attempts(tenant_id, invoice_id, created_at DESC);
