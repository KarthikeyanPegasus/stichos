-- Buyer-supplier messaging per sales order.

CREATE TABLE order_messages (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  order_id        UUID NOT NULL,
  customer_id     UUID NOT NULL,
  account_id      UUID REFERENCES customer_accounts(id) ON DELETE SET NULL,
  author_user_id  UUID REFERENCES users(id) ON DELETE SET NULL,
  author_role     VARCHAR(20) NOT NULL CHECK (author_role IN ('buyer','supplier')),
  author_name     VARCHAR(160) NOT NULL,
  body            TEXT NOT NULL,
  buyer_read_at   TIMESTAMPTZ,
  supplier_read_at TIMESTAMPTZ,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, order_id) REFERENCES sales_orders(tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX order_messages_order_idx ON order_messages(tenant_id, order_id, created_at);
CREATE INDEX order_messages_tenant_idx ON order_messages(tenant_id, created_at DESC);
