-- Work centers, capacity planning and outsourced production operations.

CREATE TABLE work_centers (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code             VARCHAR(40) NOT NULL,
  name             VARCHAR(160) NOT NULL,
  location_id      UUID,
  capacity_per_day NUMERIC(20,4) NOT NULL DEFAULT 0 CHECK (capacity_per_day >= 0),
  capacity_unit    VARCHAR(40) NOT NULL DEFAULT 'pcs',
  status           VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code),
  UNIQUE (tenant_id, id)
);

ALTER TABLE production_route_stages
  ADD COLUMN work_center_id UUID;
ALTER TABLE production_route_stages
  ADD CONSTRAINT production_route_stages_work_center_fk
  FOREIGN KEY (tenant_id, work_center_id) REFERENCES work_centers(tenant_id, id);

ALTER TABLE work_order_stages
  ADD COLUMN work_center_id UUID;
ALTER TABLE work_order_stages
  ADD CONSTRAINT work_order_stages_work_center_fk
  FOREIGN KEY (tenant_id, work_center_id) REFERENCES work_centers(tenant_id, id);

CREATE TABLE outsourced_operations (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  work_order_id     UUID NOT NULL,
  work_order_stage_id UUID,
  supplier_id       UUID NOT NULL,
  operation         VARCHAR(200) NOT NULL,
  sent_quantity     NUMERIC(20,6) NOT NULL CHECK (sent_quantity > 0),
  sent_date         DATE NOT NULL,
  challan_ref       VARCHAR(160),
  expected_return_date DATE,
  returned_quantity NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (returned_quantity >= 0),
  accepted_quantity NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (accepted_quantity >= 0),
  rejected_quantity NUMERIC(20,6) NOT NULL DEFAULT 0 CHECK (rejected_quantity >= 0),
  charges           NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (charges >= 0),
  status            VARCHAR(24) NOT NULL DEFAULT 'sent'
                    CHECK (status IN ('sent','partially_returned','returned','closed','cancelled')),
  notes             TEXT,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, work_order_id) REFERENCES work_orders(tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, work_order_stage_id) REFERENCES work_order_stages(tenant_id, id),
  FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers(tenant_id, id)
);
CREATE INDEX outsourced_operations_wo_idx ON outsourced_operations(tenant_id, work_order_id, created_at DESC);
