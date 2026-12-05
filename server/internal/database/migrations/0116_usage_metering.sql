-- Usage counters and metered plan entitlements beyond seats and locations.

CREATE TABLE usage_counters (
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  metric       VARCHAR(40) NOT NULL,
  period_start DATE NOT NULL,
  quantity     NUMERIC(20,4) NOT NULL DEFAULT 0,
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, metric, period_start)
);
CREATE INDEX usage_counters_metric_idx ON usage_counters(metric, period_start DESC);

CREATE TABLE usage_events (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  metric      VARCHAR(40) NOT NULL,
  quantity    NUMERIC(20,4) NOT NULL,
  source      VARCHAR(80) NOT NULL DEFAULT 'meter',
  metadata    JSONB NOT NULL DEFAULT '{}'::jsonb,
  occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX usage_events_tenant_idx ON usage_events(tenant_id, occurred_at DESC);

INSERT INTO plan_entitlements (plan_id, feature_key, limit_value, enabled, enforcement)
SELECT p.id, v.feature, v.limit_value, TRUE, 'block'
FROM plans p
JOIN (VALUES
  ('starter', 'records', 5000::bigint), ('starter', 'orders_monthly', 200::bigint),
  ('starter', 'messages_monthly', 500::bigint), ('starter', 'storage_gb', 1::bigint),
  ('growth', 'records', 50000::bigint), ('growth', 'orders_monthly', 2000::bigint),
  ('growth', 'messages_monthly', 5000::bigint), ('growth', 'storage_gb', 10::bigint),
  ('enterprise', 'records', NULL::bigint), ('enterprise', 'orders_monthly', NULL::bigint),
  ('enterprise', 'messages_monthly', NULL::bigint), ('enterprise', 'storage_gb', 100::bigint)
) AS v(plan_code, feature, limit_value) ON v.plan_code = p.code
ON CONFLICT (plan_id, feature_key) DO NOTHING;
