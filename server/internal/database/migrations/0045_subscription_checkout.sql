-- Self-service subscription checkout records.

CREATE TABLE subscription_checkouts (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id             UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  plan_id               UUID NOT NULL REFERENCES plans(id),
  coupon_id             UUID REFERENCES plan_coupons(id) ON DELETE SET NULL,
  coupon_code           VARCHAR(60),
  gross_amount          NUMERIC(19,4) NOT NULL,
  discount_amount       NUMERIC(19,4) NOT NULL DEFAULT 0,
  amount                NUMERIC(19,4) NOT NULL,
  currency              CHAR(3) NOT NULL DEFAULT 'INR',
  provider              VARCHAR(40),
  provider_checkout_id  VARCHAR(200),
  checkout_url          TEXT,
  status                VARCHAR(20) NOT NULL DEFAULT 'pending'
                        CHECK (status IN ('pending','paid','cancelled','expired')),
  created_by            UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  completed_at          TIMESTAMPTZ
);
CREATE INDEX subscription_checkouts_tenant_idx ON subscription_checkouts(tenant_id, created_at DESC);

ALTER TABLE payment_attempts
  ADD COLUMN subscription_checkout_id UUID REFERENCES subscription_checkouts(id) ON DELETE SET NULL;
