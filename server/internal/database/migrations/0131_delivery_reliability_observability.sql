-- Phase 3 delivery reliability, shared sending limits, CRM internal notification
-- retry and pending coupon redemption expiry. Additive and idempotent.

-- ---------------------------------------------------------------------------
-- Unified cross-worker email sending limit (per DB minute window)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS notification_send_windows (
  window_start TIMESTAMPTZ PRIMARY KEY,
  sent_count   INT NOT NULL DEFAULT 0 CHECK (sent_count >= 0),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- CRM internal notifications: retry/backoff/dead-letter lifecycle
-- ---------------------------------------------------------------------------
ALTER TABLE crm_internal_notifications
  DROP CONSTRAINT IF EXISTS crm_internal_notifications_status_check;
ALTER TABLE crm_internal_notifications
  ADD CONSTRAINT crm_internal_notifications_status_check
  CHECK (status IN ('queued','processing','sent','failed','dead_letter','skipped'));

ALTER TABLE crm_internal_notifications
  ADD COLUMN IF NOT EXISTS attempts INT NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS max_attempts INT NOT NULL DEFAULT 5,
  ADD COLUMN IF NOT EXISTS next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  ADD COLUMN IF NOT EXISTS locked_at TIMESTAMPTZ,
  ADD COLUMN IF NOT EXISTS provider VARCHAR(40),
  ADD COLUMN IF NOT EXISTS provider_message_id VARCHAR(240),
  ADD COLUMN IF NOT EXISTS dead_letter_at TIMESTAMPTZ,
  ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now();

CREATE INDEX IF NOT EXISTS crm_internal_notifications_due_idx
  ON crm_internal_notifications(status, next_attempt_at);

-- ---------------------------------------------------------------------------
-- Coupon pending redemption expiry configuration and lookup index
-- ---------------------------------------------------------------------------
INSERT INTO crm_settings (key, value)
VALUES ('coupon_pending_redemption_ttl_minutes', '1440'::jsonb)
ON CONFLICT (key) DO NOTHING;

CREATE INDEX IF NOT EXISTS crm_coupon_redemptions_pending_idx
  ON crm_coupon_redemptions(redemption_status, payment_status, applied_at);
