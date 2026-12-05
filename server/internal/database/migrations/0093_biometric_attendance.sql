-- Biometric/device attendance punches.

ALTER TABLE workers ADD COLUMN biometric_id VARCHAR(80);
CREATE UNIQUE INDEX workers_biometric_idx ON workers(tenant_id, biometric_id) WHERE biometric_id IS NOT NULL;

CREATE TABLE attendance_devices (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name         VARCHAR(160) NOT NULL,
  identifier   VARCHAR(120) NOT NULL DEFAULT '',
  token_hash   TEXT NOT NULL UNIQUE,
  token_prefix VARCHAR(12) NOT NULL,
  location_id  UUID,
  enabled      BOOLEAN NOT NULL DEFAULT TRUE,
  last_seen_at TIMESTAMPTZ,
  created_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE biometric_punches (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  device_id        UUID NOT NULL REFERENCES attendance_devices(id) ON DELETE CASCADE,
  worker_id        UUID,
  external_user_id VARCHAR(120) NOT NULL,
  punch_time       TIMESTAMPTZ NOT NULL,
  direction        VARCHAR(10) NOT NULL DEFAULT 'unknown' CHECK (direction IN ('in','out','unknown')),
  raw_payload      JSONB NOT NULL DEFAULT '{}'::jsonb,
  attendance_id    UUID REFERENCES worker_attendance(id) ON DELETE SET NULL,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, device_id, external_user_id, punch_time, direction)
);
CREATE INDEX biometric_punches_worker_idx ON biometric_punches(tenant_id, worker_id, punch_time DESC);
