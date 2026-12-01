-- Production routes, work orders, stages and daily production entries.

CREATE TABLE production_routes (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code       VARCHAR(40) NOT NULL,
  name       VARCHAR(160) NOT NULL,
  revision   INT NOT NULL DEFAULT 1,
  status     VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code),
  UNIQUE (tenant_id, id)
);

CREATE TABLE production_route_stages (
  id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id               UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  route_id                UUID NOT NULL,
  stage_code              VARCHAR(40) NOT NULL,
  name                    VARCHAR(160) NOT NULL,
  sequence                INT NOT NULL,
  qc_required             BOOLEAN NOT NULL DEFAULT FALSE,
  expected_duration_minutes INT NOT NULL DEFAULT 0,
  FOREIGN KEY (tenant_id, route_id) REFERENCES production_routes(tenant_id, id) ON DELETE CASCADE,
  UNIQUE (tenant_id, route_id, sequence)
);

CREATE TABLE work_orders (
  id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id           UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  work_order_number   VARCHAR(40) NOT NULL,
  sales_order_id      UUID,
  description         VARCHAR(300) NOT NULL,
  product_id          UUID,
  target_quantity     NUMERIC(20,6) NOT NULL CHECK (target_quantity > 0),
  completed_quantity  NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (completed_quantity >= 0),
  rejected_quantity   NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (rejected_quantity >= 0),
  route_id            UUID,
  planned_start       DATE,
  planned_end         DATE,
  actual_start        TIMESTAMPTZ,
  actual_end          TIMESTAMPTZ,
  status              VARCHAR(30) NOT NULL DEFAULT 'draft'
                      CHECK (status IN ('draft','planned','released','in_progress','partially_completed','completed','closed','on_hold','cancelled')),
  priority            VARCHAR(20) NOT NULL DEFAULT 'normal' CHECK (priority IN ('low','normal','high','urgent')),
  notes               TEXT,
  created_by          UUID REFERENCES users(id) ON DELETE SET NULL,
  version             INT NOT NULL DEFAULT 1,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, work_order_number),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, sales_order_id) REFERENCES sales_orders(tenant_id, id),
  FOREIGN KEY (tenant_id, route_id) REFERENCES production_routes(tenant_id, id)
);
CREATE INDEX work_orders_tenant_status_idx ON work_orders(tenant_id, status);
CREATE INDEX work_orders_tenant_dates_idx ON work_orders(tenant_id, planned_start, planned_end);

CREATE TABLE work_order_stages (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  work_order_id    UUID NOT NULL,
  route_stage_id   UUID,
  stage_code       VARCHAR(40) NOT NULL,
  name             VARCHAR(160) NOT NULL,
  sequence         INT NOT NULL,
  planned_quantity NUMERIC(20,6) NOT NULL,
  input_quantity   NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (input_quantity >= 0),
  good_quantity    NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (good_quantity >= 0),
  rework_quantity  NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (rework_quantity >= 0),
  reject_quantity  NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (reject_quantity >= 0),
  status           VARCHAR(30) NOT NULL DEFAULT 'pending'
                   CHECK (status IN ('pending','ready','in_progress','paused','awaiting_qc','accepted','rework','rejected','completed','skipped','cancelled')),
  planned_start    DATE,
  planned_end      DATE,
  actual_start     TIMESTAMPTZ,
  actual_end       TIMESTAMPTZ,
  FOREIGN KEY (tenant_id, work_order_id) REFERENCES work_orders(tenant_id, id) ON DELETE CASCADE,
  UNIQUE (tenant_id, id)
);
CREATE INDEX work_order_stages_wo_idx ON work_order_stages(tenant_id, work_order_id, sequence);

CREATE TABLE production_entries (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id             UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  entry_number          VARCHAR(40) NOT NULL,
  work_order_id         UUID NOT NULL,
  work_order_stage_id   UUID,
  production_date       DATE NOT NULL,
  worker_id             UUID,
  machine_id            UUID,
  input_quantity        NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (input_quantity >= 0),
  good_quantity         NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (good_quantity >= 0),
  reject_quantity       NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (reject_quantity >= 0),
  rework_quantity       NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (rework_quantity >= 0),
  hours_worked          NUMERIC(9,2) NOT NULL DEFAULT 0 CHECK (hours_worked >= 0),
  notes                 TEXT,
  status                VARCHAR(20) NOT NULL DEFAULT 'posted' CHECK (status IN ('draft','posted','reversed')),
  entered_by            UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, entry_number),
  FOREIGN KEY (tenant_id, work_order_id) REFERENCES work_orders(tenant_id, id),
  FOREIGN KEY (tenant_id, work_order_stage_id) REFERENCES work_order_stages(tenant_id, id)
);
CREATE INDEX production_entries_tenant_date_idx ON production_entries(tenant_id, production_date DESC);
CREATE INDEX production_entries_wo_idx ON production_entries(tenant_id, work_order_id);
