-- Security and operations alert rules and events for SIEM integration.

CREATE TABLE alert_rules (
  key            VARCHAR(60) PRIMARY KEY,
  name           VARCHAR(160) NOT NULL,
  description    TEXT NOT NULL DEFAULT '',
  event_action   VARCHAR(120) NOT NULL,
  threshold      INT NOT NULL DEFAULT 1 CHECK (threshold > 0),
  window_minutes INT NOT NULL DEFAULT 15 CHECK (window_minutes > 0),
  severity       VARCHAR(20) NOT NULL DEFAULT 'medium' CHECK (severity IN ('low','medium','high','critical')),
  enabled        BOOLEAN NOT NULL DEFAULT TRUE
);

INSERT INTO alert_rules (key, name, description, event_action, threshold, window_minutes, severity) VALUES
  ('failed_logins', 'Repeated sign-in failures', 'More failed staff or buyer sign-ins than the threshold.', 'auth.login_failed', 10, 15, 'high'),
  ('impersonation', 'Platform impersonation started', 'A platform administrator impersonated a tenant.', 'platform.impersonation.started', 1, 5, 'high'),
  ('data_exports', 'Bulk data exports', 'Unusually many data exports in the window.', 'data.exported', 20, 60, 'medium'),
  ('gst_failures', 'GST submission failures', 'GSP rejected an e-invoice or e-way bill submission.', 'gst.document.failed', 5, 60, 'medium')
ON CONFLICT (key) DO NOTHING;

CREATE TABLE alert_events (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  rule_key        VARCHAR(60) NOT NULL REFERENCES alert_rules(key) ON DELETE CASCADE,
  severity        VARCHAR(20) NOT NULL,
  title           VARCHAR(200) NOT NULL,
  body            TEXT NOT NULL DEFAULT '',
  payload         JSONB NOT NULL DEFAULT '{}'::jsonb,
  status          VARCHAR(20) NOT NULL DEFAULT 'open' CHECK (status IN ('open','acknowledged','resolved')),
  acknowledged_by UUID REFERENCES users(id) ON DELETE SET NULL,
  acknowledged_at TIMESTAMPTZ,
  resolved_at     TIMESTAMPTZ,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX alert_events_status_idx ON alert_events(status, created_at DESC);
CREATE INDEX alert_events_rule_idx ON alert_events(rule_key, created_at DESC);
