-- Workforce, attendance, machines, downtime and maintenance.

CREATE TABLE workers (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  worker_code     VARCHAR(40) NOT NULL,
  name            VARCHAR(160) NOT NULL,
  phone           VARCHAR(32),
  employment_type VARCHAR(30) NOT NULL DEFAULT 'permanent' CHECK (employment_type IN ('permanent','contract','daily','temporary')),
  wage_type       VARCHAR(20) NOT NULL DEFAULT 'monthly' CHECK (wage_type IN ('monthly','daily','hourly','piece_rate')),
  rate            NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (rate >= 0),
  joining_date    DATE,
  status          VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  address_json    JSONB NOT NULL DEFAULT '{}'::jsonb,
  notes           TEXT,
  version         INT NOT NULL DEFAULT 1,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, worker_code),
  UNIQUE (tenant_id, id)
);
CREATE INDEX workers_tenant_name_idx ON workers(tenant_id, name);
CREATE TRIGGER workers_set_updated_at BEFORE UPDATE ON workers
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE skills (
  id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code      VARCHAR(40) NOT NULL,
  name      VARCHAR(120) NOT NULL,
  UNIQUE (tenant_id, code)
);

CREATE TABLE worker_skills (
  worker_id   UUID NOT NULL REFERENCES workers(id) ON DELETE CASCADE,
  skill_id    UUID NOT NULL REFERENCES skills(id) ON DELETE CASCADE,
  proficiency VARCHAR(20) NOT NULL DEFAULT 'intermediate',
  PRIMARY KEY (worker_id, skill_id)
);

CREATE TABLE worker_attendance (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  worker_id       UUID NOT NULL,
  attendance_date DATE NOT NULL,
  shift           VARCHAR(40),
  status          VARCHAR(20) NOT NULL DEFAULT 'present' CHECK (status IN ('present','absent','leave','half_day')),
  hours           NUMERIC(9,2) NOT NULL DEFAULT 0 CHECK (hours >= 0),
  overtime_hours  NUMERIC(9,2) NOT NULL DEFAULT 0 CHECK (overtime_hours >= 0),
  notes           TEXT,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, worker_id, attendance_date),
  FOREIGN KEY (tenant_id, worker_id) REFERENCES workers(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX worker_attendance_tenant_date_idx ON worker_attendance(tenant_id, attendance_date DESC);

CREATE TABLE machines (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  machine_code  VARCHAR(40) NOT NULL,
  name          VARCHAR(160) NOT NULL,
  machine_type  VARCHAR(80),
  manufacturer  VARCHAR(120),
  model         VARCHAR(120),
  serial_number VARCHAR(120),
  location_id   UUID,
  capacity      NUMERIC(20,4),
  capacity_unit VARCHAR(40),
  purchase_date DATE,
  purchase_cost NUMERIC(19,4),
  status        VARCHAR(20) NOT NULL DEFAULT 'available'
                CHECK (status IN ('available','in_use','breakdown','maintenance','inactive')),
  notes         TEXT,
  version       INT NOT NULL DEFAULT 1,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, machine_code),
  UNIQUE (tenant_id, id)
);
CREATE INDEX machines_tenant_status_idx ON machines(tenant_id, status);
CREATE TRIGGER machines_set_updated_at BEFORE UPDATE ON machines
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE machine_downtime (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  machine_id UUID NOT NULL,
  start_at   TIMESTAMPTZ NOT NULL,
  end_at     TIMESTAMPTZ,
  category   VARCHAR(60) NOT NULL,
  reason     TEXT,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, machine_id) REFERENCES machines(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX machine_downtime_machine_idx ON machine_downtime(tenant_id, machine_id, start_at DESC);

CREATE TABLE maintenance_schedules (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  machine_id     UUID NOT NULL,
  frequency_days INT NOT NULL CHECK (frequency_days > 0),
  next_due       DATE NOT NULL,
  checklist      TEXT,
  active         BOOLEAN NOT NULL DEFAULT TRUE,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, machine_id) REFERENCES machines(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX maintenance_schedules_due_idx ON maintenance_schedules(tenant_id, next_due) WHERE active;

CREATE TABLE maintenance_records (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  machine_id        UUID NOT NULL,
  maintenance_date  DATE NOT NULL,
  technician        VARCHAR(160),
  work_performed    TEXT NOT NULL,
  cost              NUMERIC(19,4) NOT NULL DEFAULT 0,
  next_due          DATE,
  notes             TEXT,
  created_by        UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, machine_id) REFERENCES machines(tenant_id, id) ON DELETE CASCADE
);
