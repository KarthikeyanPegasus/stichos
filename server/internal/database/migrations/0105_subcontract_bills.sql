-- Subcontract bill reconciliation against outsourced operations.

CREATE TABLE subcontract_bills (
  id                     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id              UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  outsourced_operation_id UUID NOT NULL REFERENCES outsourced_operations(id) ON DELETE CASCADE,
  supplier_id            UUID NOT NULL,
  bill_number            VARCHAR(80) NOT NULL,
  bill_date              DATE NOT NULL,
  invoice_quantity       NUMERIC(20,6) NOT NULL DEFAULT 0,
  invoice_amount         NUMERIC(19,4) NOT NULL DEFAULT 0,
  accepted_quantity      NUMERIC(20,6) NOT NULL DEFAULT 0,
  expected_amount        NUMERIC(19,4) NOT NULL DEFAULT 0,
  quantity_variance      NUMERIC(20,6) NOT NULL DEFAULT 0,
  amount_variance        NUMERIC(19,4) NOT NULL DEFAULT 0,
  status                 VARCHAR(20) NOT NULL DEFAULT 'pending'
                         CHECK (status IN ('pending','matched','disputed','approved')),
  notes                  TEXT,
  created_by             UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, supplier_id, bill_number)
);
CREATE INDEX subcontract_bills_operation_idx ON subcontract_bills(tenant_id, outsourced_operation_id, bill_date DESC);
