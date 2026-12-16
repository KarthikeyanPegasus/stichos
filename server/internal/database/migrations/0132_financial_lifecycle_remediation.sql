-- Financial lifecycle remediation: explicit checkout states, reconciliation
-- records and one-invoice-per-checkout protection. Forward-only; preserves
-- existing financial rows. Historical migrations 0128/0130/0131 are unchanged.

ALTER TABLE subscription_checkouts
  ALTER COLUMN status TYPE VARCHAR(32),
  DROP CONSTRAINT IF EXISTS subscription_checkouts_status_check;
ALTER TABLE subscription_checkouts
  ADD CONSTRAINT subscription_checkouts_status_check
  CHECK (status IN ('pending','paid','cancelled','expired','failed','superseded','reconciliation_required'));

ALTER TABLE subscription_checkouts
  ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  ADD COLUMN IF NOT EXISTS status_reason TEXT;

-- A checkout may produce at most one subscription invoice, even under
-- duplicate/concurrent payment callbacks. Existing duplicate rows must be
-- reconciled by an operator before this migration is applied.
CREATE UNIQUE INDEX IF NOT EXISTS subscription_invoices_checkout_uq
  ON subscription_invoices(checkout_id)
  WHERE checkout_id IS NOT NULL;

-- Obsolete/late/unknown provider payments are recorded for safe refund or
-- manual reconciliation instead of being lost or blindly activating a second
-- subscription purchase.
CREATE TABLE IF NOT EXISTS payment_reconciliations (
  id                       UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id                UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  subscription_checkout_id UUID REFERENCES subscription_checkouts(id) ON DELETE SET NULL,
  payment_attempt_id       UUID REFERENCES payment_attempts(id) ON DELETE SET NULL,
  reason                   VARCHAR(80) NOT NULL,
  status                   VARCHAR(24) NOT NULL DEFAULT 'open'
                           CHECK (status IN ('open','in_progress','refund_pending','refunded','resolved','dismissed')),
  provider                 VARCHAR(40),
  provider_order_id        VARCHAR(200),
  provider_payment_id      VARCHAR(200),
  amount                   NUMERIC(19,4) NOT NULL DEFAULT 0,
  currency                 CHAR(3) NOT NULL DEFAULT 'INR',
  idempotency_key          TEXT NOT NULL UNIQUE,
  details                  JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at               TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS payment_reconciliations_tenant_idx
  ON payment_reconciliations(tenant_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS payment_reconciliations_checkout_idx
  ON payment_reconciliations(subscription_checkout_id);
CREATE INDEX IF NOT EXISTS payment_reconciliations_attempt_idx
  ON payment_reconciliations(payment_attempt_id);

DROP TRIGGER IF EXISTS payment_reconciliations_set_updated_at ON payment_reconciliations;
CREATE TRIGGER payment_reconciliations_set_updated_at
  BEFORE UPDATE ON payment_reconciliations
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();
