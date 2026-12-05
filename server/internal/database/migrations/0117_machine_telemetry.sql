-- Machine telemetry rules, daily rollups and threshold alerts.

CREATE TABLE machine_telemetry_rules (
  tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  machine_id         UUID NOT NULL,
  min_value          NUMERIC(20,6),
  max_value          NUMERIC(20,6),
  idle_after_minutes INT NOT NULL DEFAULT 30 CHECK (idle_after_minutes > 0),
  enabled            BOOLEAN NOT NULL DEFAULT TRUE,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, machine_id),
  FOREIGN KEY (tenant_id, machine_id) REFERENCES machines(tenant_id, id) ON DELETE CASCADE
);

CREATE TABLE machine_telemetry_daily (
  tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  machine_id         UUID NOT NULL,
  day                DATE NOT NULL,
  readings           INT NOT NULL DEFAULT 0,
  running_readings   INT NOT NULL DEFAULT 0,
  idle_readings      INT NOT NULL DEFAULT 0,
  breakdown_readings INT NOT NULL DEFAULT 0,
  avg_value          NUMERIC(20,6),
  min_value          NUMERIC(20,6),
  max_value          NUMERIC(20,6),
  last_value         NUMERIC(20,6),
  last_unit          VARCHAR(30),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, machine_id, day),
  FOREIGN KEY (tenant_id, machine_id) REFERENCES machines(tenant_id, id) ON DELETE CASCADE
);

INSERT INTO alert_rules (key, name, description, event_action, threshold, window_minutes, severity) VALUES
  ('machine_telemetry', 'Machine telemetry threshold',
   'A linked machine reading breached its configured limits or went offline.',
   'platform.machine_telemetry_alert', 1, 60, 'high')
ON CONFLICT (key) DO NOTHING;
