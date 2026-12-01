-- Working hours, holidays, leave management, integration credentials and MCP servers.

CREATE TABLE tenant_working_hours (
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  day_of_week    INT NOT NULL CHECK (day_of_week BETWEEN 1 AND 7),
  is_working_day BOOLEAN NOT NULL DEFAULT TRUE,
  start_time     TIME NOT NULL DEFAULT '09:00',
  end_time       TIME NOT NULL DEFAULT '18:00',
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, day_of_week)
);

CREATE TABLE tenant_holidays (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name        VARCHAR(160) NOT NULL,
  holiday_date DATE NOT NULL,
  end_date    DATE,
  is_paid     BOOLEAN NOT NULL DEFAULT TRUE,
  notes       TEXT,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, holiday_date, name)
);
CREATE INDEX tenant_holidays_date_idx ON tenant_holidays(tenant_id, holiday_date);

CREATE TABLE tenant_leave_types (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code          VARCHAR(40) NOT NULL,
  name          VARCHAR(120) NOT NULL,
  is_paid       BOOLEAN NOT NULL DEFAULT TRUE,
  annual_quota  NUMERIC(6,1) NOT NULL DEFAULT 0 CHECK (annual_quota >= 0),
  status        VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code),
  UNIQUE (tenant_id, id)
);

CREATE TABLE worker_leaves (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  worker_id     UUID NOT NULL,
  leave_type_id UUID NOT NULL,
  start_date    DATE NOT NULL,
  end_date      DATE NOT NULL,
  days          NUMERIC(6,1) NOT NULL CHECK (days > 0),
  status        VARCHAR(20) NOT NULL DEFAULT 'pending'
                CHECK (status IN ('pending','approved','rejected','cancelled')),
  reason        TEXT,
  approved_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, worker_id) REFERENCES workers(tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, leave_type_id) REFERENCES tenant_leave_types(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX worker_leaves_tenant_worker_idx ON worker_leaves(tenant_id, worker_id, start_date DESC);
CREATE TRIGGER worker_leaves_set_updated_at BEFORE UPDATE ON worker_leaves
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE tenant_integrations (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  category    VARCHAR(30) NOT NULL CHECK (category IN ('payment','calendar','notification')),
  provider    VARCHAR(40) NOT NULL,
  enabled     BOOLEAN NOT NULL DEFAULT FALSE,
  config      JSONB NOT NULL DEFAULT '{}'::jsonb,
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, category, provider)
);

CREATE TABLE tenant_mcp_servers (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name        VARCHAR(120) NOT NULL,
  transport   VARCHAR(20) NOT NULL DEFAULT 'http' CHECK (transport IN ('http','sse','stdio')),
  endpoint    TEXT NOT NULL,
  auth_token  TEXT,
  enabled     BOOLEAN NOT NULL DEFAULT TRUE,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX tenant_mcp_servers_idx ON tenant_mcp_servers(tenant_id, created_at DESC);
CREATE TRIGGER tenant_mcp_servers_set_updated_at BEFORE UPDATE ON tenant_mcp_servers
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();
