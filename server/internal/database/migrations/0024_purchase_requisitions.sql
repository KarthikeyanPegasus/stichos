-- Internal purchase requisitions and conversion to purchase orders.

CREATE TABLE purchase_requisitions (
  id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id            UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  requisition_number   VARCHAR(40) NOT NULL,
  requested_by         VARCHAR(160),
  department           VARCHAR(80),
  required_date        DATE NOT NULL,
  status               VARCHAR(20) NOT NULL DEFAULT 'draft'
                       CHECK (status IN ('draft','submitted','approved','rejected','converted','cancelled')),
  notes                TEXT,
  purchase_order_id    UUID,
  created_by           UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_by          UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_at          TIMESTAMPTZ,
  created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, requisition_number),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, purchase_order_id) REFERENCES purchase_orders(tenant_id, id)
);
CREATE INDEX purchase_requisitions_tenant_status_idx ON purchase_requisitions(tenant_id, status);

CREATE TABLE purchase_requisition_lines (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id             UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  requisition_id        UUID NOT NULL,
  material_id           UUID NOT NULL,
  description           VARCHAR(300) NOT NULL,
  quantity              NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  unit_id               UUID,
  estimated_unit_rate   NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (estimated_unit_rate >= 0),
  sort_order            INT NOT NULL DEFAULT 0,
  FOREIGN KEY (tenant_id, requisition_id) REFERENCES purchase_requisitions(tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, material_id) REFERENCES materials(tenant_id, id)
);
CREATE INDEX purchase_requisition_lines_req_idx ON purchase_requisition_lines(tenant_id, requisition_id);
