-- Delivery route planning and vehicle allocation.

CREATE TABLE vehicles (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code          VARCHAR(40) NOT NULL,
  name          VARCHAR(160) NOT NULL,
  vehicle_type  VARCHAR(60) NOT NULL DEFAULT 'truck',
  registration  VARCHAR(40),
  capacity_kg   NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (capacity_kg >= 0),
  capacity_volume NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (capacity_volume >= 0),
  driver_name   VARCHAR(160),
  driver_phone  VARCHAR(32),
  active        BOOLEAN NOT NULL DEFAULT TRUE,
  notes         TEXT,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code),
  UNIQUE (tenant_id, id)
);

CREATE TABLE delivery_runs (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  run_number   VARCHAR(40) NOT NULL,
  run_date     DATE NOT NULL,
  vehicle_id   UUID,
  driver_name  VARCHAR(160) NOT NULL DEFAULT '',
  status       VARCHAR(20) NOT NULL DEFAULT 'planned' CHECK (status IN ('planned','dispatched','completed','cancelled')),
  total_weight NUMERIC(19,4) NOT NULL DEFAULT 0,
  notes        TEXT,
  created_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, run_number),
  FOREIGN KEY (tenant_id, vehicle_id) REFERENCES vehicles(tenant_id, id) ON DELETE SET NULL
);
CREATE INDEX delivery_runs_date_idx ON delivery_runs(tenant_id, run_date DESC);

CREATE TABLE delivery_run_stops (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  run_id      UUID NOT NULL REFERENCES delivery_runs(id) ON DELETE CASCADE,
  delivery_id UUID NOT NULL REFERENCES deliveries(id) ON DELETE CASCADE,
  sequence    INT NOT NULL DEFAULT 1,
  eta         VARCHAR(20),
  notes       TEXT,
  status      VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','delivered','failed')),
  UNIQUE (tenant_id, run_id, delivery_id),
  UNIQUE (tenant_id, run_id, sequence)
);
CREATE INDEX delivery_run_stops_run_idx ON delivery_run_stops(tenant_id, run_id, sequence);
