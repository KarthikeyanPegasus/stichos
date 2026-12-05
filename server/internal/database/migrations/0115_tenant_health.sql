-- Tenant health scoring and inactivity alerts.

INSERT INTO alert_rules (key, name, description, event_action, threshold, window_minutes, severity) VALUES
  ('tenant_inactivity', 'Tenant inactivity',
   'A trial or paying tenant has had no recorded activity beyond the threshold.',
   'platform.tenant_inactivity_detected', 1, 1440, 'medium')
ON CONFLICT (key) DO NOTHING;

ALTER TABLE alert_events
  ADD COLUMN tenant_id UUID REFERENCES tenants(id) ON DELETE SET NULL;
CREATE INDEX alert_events_tenant_idx ON alert_events(tenant_id, rule_key, created_at DESC);
