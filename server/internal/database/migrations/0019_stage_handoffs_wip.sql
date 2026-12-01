-- Stage handoffs between production stages.

CREATE TABLE stage_handoffs (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  work_order_id  UUID NOT NULL,
  from_stage_id  UUID NOT NULL,
  to_stage_id    UUID NOT NULL,
  quantity       NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  handoff_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  accepted_by    UUID REFERENCES users(id) ON DELETE SET NULL,
  notes          TEXT,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, work_order_id) REFERENCES work_orders(tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, from_stage_id) REFERENCES work_order_stages(tenant_id, id),
  FOREIGN KEY (tenant_id, to_stage_id) REFERENCES work_order_stages(tenant_id, id)
);
CREATE INDEX stage_handoffs_wo_idx ON stage_handoffs(tenant_id, work_order_id, handoff_at DESC);
CREATE INDEX stage_handoffs_from_idx ON stage_handoffs(tenant_id, from_stage_id);
