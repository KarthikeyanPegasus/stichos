-- Platform-owned payment providers used for SaaS plan purchases and renewals.
-- Credentials are sealed by the API before being stored, matching tenant
-- integration credentials.

CREATE TABLE platform_payment_providers (
  provider   VARCHAR(40) PRIMARY KEY,
  enabled    BOOLEAN NOT NULL DEFAULT FALSE,
  config     JSONB NOT NULL DEFAULT '{}'::jsonb,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO platform_payment_providers (provider, enabled)
VALUES ('razorpay', FALSE)
ON CONFLICT (provider) DO NOTHING;
