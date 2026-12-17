-- Organization notification template changes require Super Admin approval
-- before becoming the live organization override, plus a per-plan entitlement
-- controlling which plans may request template edits.

CREATE TABLE IF NOT EXISTS organization_notification_template_changes (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  event_key     VARCHAR(120) NOT NULL REFERENCES notification_events(key) ON DELETE CASCADE,
  action        VARCHAR(16) NOT NULL DEFAULT 'update' CHECK (action IN ('update','reset')),
  subject       VARCHAR(400) NOT NULL DEFAULT '',
  html_body     TEXT NOT NULL DEFAULT '',
  text_body     TEXT NOT NULL DEFAULT '',
  status        VARCHAR(16) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected','withdrawn')),
  requested_by  UUID REFERENCES users(id) ON DELETE SET NULL,
  requested_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  reviewed_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  reviewed_at   TIMESTAMPTZ,
  review_note   TEXT,
  applied_at    TIMESTAMPTZ,
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One pending change per organization/event; resubmitting updates that pending
-- request while reviewed changes remain in history.
CREATE UNIQUE INDEX IF NOT EXISTS organization_notification_template_changes_pending_uq
  ON organization_notification_template_changes(tenant_id, event_key)
  WHERE status='pending';
CREATE INDEX IF NOT EXISTS organization_notification_template_changes_tenant_idx
  ON organization_notification_template_changes(tenant_id, requested_at DESC);
CREATE INDEX IF NOT EXISTS organization_notification_template_changes_status_idx
  ON organization_notification_template_changes(status, requested_at DESC);

DROP TRIGGER IF EXISTS organization_notification_template_changes_set_updated_at
  ON organization_notification_template_changes;
CREATE TRIGGER organization_notification_template_changes_set_updated_at
  BEFORE UPDATE ON organization_notification_template_changes
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Existing plans retain template customization until a Super Admin explicitly
-- disables it for that plan. Missing entitlement rows are treated as enabled
-- for backward compatibility; Plan & pricing lets Super Admin set true/false.
INSERT INTO plan_entitlements (plan_id, feature_key, limit_value, enabled, enforcement)
SELECT p.id, 'notifications.template_customization', NULL, TRUE, 'block'
FROM plans p
ON CONFLICT (plan_id, feature_key) DO NOTHING;
