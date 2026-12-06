-- Plan module entitlements. These boolean features let a plan enable or disable
-- whole product modules. Starter keeps the core sales/inventory/billing stack;
-- Growth unlocks operations and buyer-facing modules; Enterprise adds governance.
-- Values can be changed per plan from the platform console.

INSERT INTO plan_entitlements (plan_id, feature_key, limit_value, enabled, enforcement)
SELECT p.id, v.feature_key, NULL,
       CASE p.code
         WHEN 'starter' THEN v.starter
         WHEN 'growth' THEN v.growth
         ELSE v.enterprise
       END,
       'block'
FROM plans p
CROSS JOIN (VALUES
  ('module.planning',         FALSE, TRUE,  TRUE),
  ('module.workforce',        FALSE, TRUE,  TRUE),
  ('module.machines',         FALSE, TRUE,  TRUE),
  ('module.quality',          FALSE, TRUE,  TRUE),
  ('module.procurement',      FALSE, TRUE,  TRUE),
  ('module.storefront',       FALSE, TRUE,  TRUE),
  ('module.integrations',     FALSE, TRUE,  TRUE),
  ('module.advanced_reports', FALSE, TRUE,  TRUE),
  ('module.api',              FALSE, FALSE, TRUE),
  ('module.custom_roles',     FALSE, FALSE, TRUE),
  ('module.compliance',       FALSE, FALSE, TRUE)
) AS v(feature_key, starter, growth, enterprise)
WHERE p.code IN ('starter', 'growth', 'enterprise')
ON CONFLICT (plan_id, feature_key)
DO UPDATE SET enabled = EXCLUDED.enabled, enforcement = 'block';
