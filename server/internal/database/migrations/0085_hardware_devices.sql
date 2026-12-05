-- Hardware devices and readings for barcode scanners, weighbridges and machines.

CREATE TABLE hardware_devices (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name         VARCHAR(160) NOT NULL,
  kind         VARCHAR(30) NOT NULL
               CHECK (kind IN ('barcode_scanner','weighbridge','machine','generic')),
  token_hash   TEXT NOT NULL UNIQUE,
  token_prefix VARCHAR(12) NOT NULL,
  machine_id   UUID,
  location_id  UUID,
  auto_issue   BOOLEAN NOT NULL DEFAULT FALSE,
  enabled      BOOLEAN NOT NULL DEFAULT TRUE,
  last_seen_at TIMESTAMPTZ,
  created_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, machine_id) REFERENCES machines(tenant_id, id) ON DELETE SET NULL
);
CREATE INDEX hardware_devices_tenant_idx ON hardware_devices(tenant_id, created_at DESC);

CREATE TABLE hardware_readings (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  device_id   UUID NOT NULL REFERENCES hardware_devices(id) ON DELETE CASCADE,
  kind        VARCHAR(30) NOT NULL,
  value       NUMERIC(20,6),
  unit        VARCHAR(30),
  barcode     VARCHAR(160),
  material_id UUID REFERENCES materials(id) ON DELETE SET NULL,
  product_id  UUID REFERENCES products(id) ON DELETE SET NULL,
  machine_id  UUID,
  status      VARCHAR(30),
  payload     JSONB NOT NULL DEFAULT '{}'::jsonb,
  recorded_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX hardware_readings_device_idx ON hardware_readings(tenant_id, device_id, recorded_at DESC);
CREATE INDEX hardware_readings_tenant_idx ON hardware_readings(tenant_id, recorded_at DESC);
