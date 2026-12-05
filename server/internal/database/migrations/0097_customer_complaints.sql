-- Customer complaints linked to returns and orders.

CREATE TABLE customer_complaints (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  complaint_number   VARCHAR(40) NOT NULL,
  customer_id        UUID NOT NULL,
  sales_order_id     UUID,
  customer_return_id UUID REFERENCES customer_returns(id) ON DELETE SET NULL,
  complaint_date     DATE NOT NULL,
  category           VARCHAR(30) NOT NULL DEFAULT 'quality'
                     CHECK (category IN ('quality','delivery','quantity','packaging','service','other')),
  severity           VARCHAR(20) NOT NULL DEFAULT 'medium'
                     CHECK (severity IN ('low','medium','high','critical')),
  description        TEXT NOT NULL,
  root_cause         TEXT,
  corrective_action  TEXT,
  status             VARCHAR(20) NOT NULL DEFAULT 'open'
                     CHECK (status IN ('open','investigating','resolved','rejected')),
  owner_user_id      UUID REFERENCES users(id) ON DELETE SET NULL,
  resolved_at        TIMESTAMPTZ,
  created_by         UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, complaint_number),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id),
  FOREIGN KEY (tenant_id, sales_order_id) REFERENCES sales_orders(tenant_id, id)
);
CREATE INDEX customer_complaints_tenant_date_idx ON customer_complaints(tenant_id, complaint_date DESC);
