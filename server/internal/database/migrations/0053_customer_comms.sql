-- Customer communication log and order confirmation tracking.

CREATE TABLE customer_communications (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  customer_id    UUID NOT NULL,
  channel        VARCHAR(20) NOT NULL
                 CHECK (channel IN ('email','whatsapp','call','meeting','note')),
  direction      VARCHAR(10) NOT NULL DEFAULT 'outbound'
                 CHECK (direction IN ('outbound','inbound')),
  subject        VARCHAR(240) NOT NULL DEFAULT '',
  body           TEXT NOT NULL DEFAULT '',
  occurred_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  follow_up_at   TIMESTAMPTZ,
  follow_up_done BOOLEAN NOT NULL DEFAULT FALSE,
  created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX customer_communications_customer_idx
  ON customer_communications(tenant_id, customer_id, occurred_at DESC);
CREATE INDEX customer_communications_follow_up_idx
  ON customer_communications(tenant_id, follow_up_at)
  WHERE follow_up_at IS NOT NULL AND follow_up_done = FALSE;

ALTER TABLE sales_orders ADD COLUMN confirmation_sent_at TIMESTAMPTZ;
