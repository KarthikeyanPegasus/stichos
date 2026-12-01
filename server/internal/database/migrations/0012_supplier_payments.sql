-- Supplier payments and bill allocations.

CREATE TABLE supplier_payments (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  payment_number VARCHAR(40) NOT NULL,
  supplier_id    UUID NOT NULL,
  payment_date   DATE NOT NULL,
  amount         NUMERIC(19,4) NOT NULL CHECK (amount > 0),
  method         VARCHAR(30) NOT NULL DEFAULT 'bank_transfer'
                 CHECK (method IN ('cash','upi','bank_transfer','cheque','card','other')),
  reference      VARCHAR(160),
  notes          TEXT,
  status         VARCHAR(20) NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','void')),
  created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, payment_number),
  FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers(tenant_id, id)
);

CREATE TABLE supplier_payment_allocations (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  payment_id  UUID NOT NULL REFERENCES supplier_payments(id) ON DELETE CASCADE,
  bill_id     UUID NOT NULL,
  amount      NUMERIC(19,4) NOT NULL CHECK (amount > 0),
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (bill_id) REFERENCES supplier_bills(id) ON DELETE CASCADE
);
CREATE INDEX supplier_payment_allocations_bill_idx ON supplier_payment_allocations(tenant_id, bill_id);
