-- Payment refunds and partial refunds against provider attempts.

ALTER TABLE payment_attempts
  ADD COLUMN refunded_amount NUMERIC(19,4) NOT NULL DEFAULT 0;

CREATE TABLE payment_refunds (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  payment_attempt_id UUID NOT NULL REFERENCES payment_attempts(id) ON DELETE CASCADE,
  invoice_id         UUID,
  customer_id        UUID,
  amount             NUMERIC(19,4) NOT NULL CHECK (amount > 0),
  currency           CHAR(3) NOT NULL DEFAULT 'INR',
  reason             TEXT NOT NULL DEFAULT '',
  status             VARCHAR(20) NOT NULL DEFAULT 'pending'
                     CHECK (status IN ('pending','submitted','processed','failed')),
  provider           VARCHAR(60),
  provider_refund_id VARCHAR(160),
  error_message      TEXT,
  requested_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  processed_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  processed_at       TIMESTAMPTZ,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX payment_refunds_tenant_idx ON payment_refunds(tenant_id, invoice_id, created_at DESC);
CREATE INDEX payment_refunds_attempt_idx ON payment_refunds(payment_attempt_id);
