-- Plans, subscriptions and entitlements.

CREATE TABLE plans (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  code             VARCHAR(60) NOT NULL UNIQUE,
  name             VARCHAR(120) NOT NULL,
  description      TEXT,
  status           VARCHAR(20) NOT NULL DEFAULT 'active',
  billing_interval VARCHAR(20) NOT NULL DEFAULT 'monthly',
  price            NUMERIC(19,4) NOT NULL DEFAULT 0,
  currency         CHAR(3) NOT NULL DEFAULT 'INR',
  trial_days       INT NOT NULL DEFAULT 14,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE plan_entitlements (
  plan_id     UUID NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
  feature_key VARCHAR(100) NOT NULL,
  limit_value BIGINT,
  enabled     BOOLEAN NOT NULL DEFAULT TRUE,
  PRIMARY KEY (plan_id, feature_key)
);

CREATE TABLE subscriptions (
  id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id               UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  plan_id                 UUID NOT NULL REFERENCES plans(id),
  status                  VARCHAR(24) NOT NULL DEFAULT 'trial'
                          CHECK (status IN ('trial','active','past_due','suspended','cancelled','expired')),
  trial_start             TIMESTAMPTZ,
  trial_end               TIMESTAMPTZ,
  period_start            TIMESTAMPTZ,
  period_end              TIMESTAMPTZ,
  provider                VARCHAR(40),
  provider_subscription_id VARCHAR(200),
  cancel_at_period_end    BOOLEAN NOT NULL DEFAULT FALSE,
  created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX subscriptions_tenant_idx ON subscriptions(tenant_id, status);

CREATE TABLE subscription_events (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL,
  subscription_id UUID NOT NULL REFERENCES subscriptions(id) ON DELETE CASCADE,
  event_type      VARCHAR(80) NOT NULL,
  payload         JSONB NOT NULL DEFAULT '{}'::jsonb,
  occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO plans (code, name, description, price, trial_days) VALUES
  ('starter', 'Starter', 'Single workshop with core sales, inventory and billing.', 1499, 14),
  ('growth', 'Growth', 'Growing manufacturer with multiple locations and approvals.', 3999, 14),
  ('enterprise', 'Enterprise', 'Multi-location operation with advanced entitlements.', 9999, 30)
ON CONFLICT (code) DO NOTHING;

INSERT INTO plan_entitlements (plan_id, feature_key, limit_value, enabled)
SELECT p.id, v.feature, v.limit_value, TRUE
FROM plans p
JOIN (VALUES
  ('starter', 'users', 5::bigint), ('starter', 'locations', 1::bigint),
  ('growth', 'users', 20::bigint), ('growth', 'locations', 5::bigint),
  ('enterprise', 'users', NULL::bigint), ('enterprise', 'locations', NULL::bigint)
) AS v(plan_code, feature, limit_value) ON v.plan_code = p.code
ON CONFLICT (plan_id, feature_key) DO NOTHING;

INSERT INTO subscriptions (tenant_id, plan_id, status, trial_start, trial_end, period_start, period_end)
SELECT t.id, p.id, 'trial', now(), now() + (p.trial_days || ' days')::interval, now(), now() + (p.trial_days || ' days')::interval
FROM tenants t
CROSS JOIN LATERAL (SELECT id, trial_days FROM plans WHERE code='starter') p
WHERE NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.tenant_id = t.id)
ON CONFLICT DO NOTHING;
