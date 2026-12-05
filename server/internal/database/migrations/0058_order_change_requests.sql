-- Buyer order change and cancellation requests.

CREATE TABLE order_change_requests (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  order_id       UUID NOT NULL,
  customer_id    UUID NOT NULL,
  account_id     UUID REFERENCES customer_accounts(id) ON DELETE SET NULL,
  request_type   VARCHAR(30) NOT NULL
                 CHECK (request_type IN ('cancel','change_quantity','change_date','change_address','other')),
  details        TEXT NOT NULL,
  status         VARCHAR(20) NOT NULL DEFAULT 'pending'
                 CHECK (status IN ('pending','approved','rejected')),
  response       TEXT,
  decided_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  decided_at     TIMESTAMPTZ,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, order_id) REFERENCES sales_orders(tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX order_change_requests_order_idx ON order_change_requests(tenant_id, order_id, created_at DESC);
CREATE INDEX order_change_requests_status_idx ON order_change_requests(tenant_id, status);
