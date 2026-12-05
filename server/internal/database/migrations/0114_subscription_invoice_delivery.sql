-- Tenant subscription invoice delivery metadata.

ALTER TABLE subscription_invoices
  ADD COLUMN emailed_to CITEXT,
  ADD COLUMN emailed_at TIMESTAMPTZ,
  ADD COLUMN email_status VARCHAR(20) DEFAULT NULL
    CHECK (email_status IS NULL OR email_status IN ('queued','sent','failed'));
