-- Buyer experience batch: product availability, checkout deposit, buyer
-- notifications and company buyer accounts.

ALTER TABLE products
  ADD COLUMN stock_status VARCHAR(20) NOT NULL DEFAULT 'made_to_order'
    CHECK (stock_status IN ('in_stock','made_to_order','out_of_stock')),
  ADD COLUMN lead_time_days INT CHECK (lead_time_days BETWEEN 0 AND 365);

ALTER TABLE tenant_storefronts
  ADD COLUMN deposit_percent INT NOT NULL DEFAULT 0
    CHECK (deposit_percent BETWEEN 0 AND 100);

ALTER TABLE payment_attempts
  ADD COLUMN order_id UUID REFERENCES sales_orders(id) ON DELETE SET NULL;

ALTER TABLE customer_accounts
  ADD COLUMN role VARCHAR(20) NOT NULL DEFAULT 'owner'
    CHECK (role IN ('owner','buyer','viewer'));

CREATE TABLE customer_account_invites (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  customer_id  UUID NOT NULL,
  email        CITEXT NOT NULL,
  display_name VARCHAR(160) NOT NULL,
  role         VARCHAR(20) NOT NULL DEFAULT 'buyer'
               CHECK (role IN ('owner','buyer','viewer')),
  token_hash   TEXT NOT NULL UNIQUE,
  invited_by   UUID REFERENCES customer_accounts(id) ON DELETE SET NULL,
  expires_at   TIMESTAMPTZ NOT NULL,
  accepted_at  TIMESTAMPTZ,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX customer_account_invites_pending_idx
  ON customer_account_invites(tenant_id, customer_id, lower(email))
  WHERE accepted_at IS NULL;

CREATE TABLE buyer_notifications (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  customer_id UUID NOT NULL,
  order_id    UUID REFERENCES sales_orders(id) ON DELETE CASCADE,
  event_key   VARCHAR(120) NOT NULL,
  title       VARCHAR(240) NOT NULL,
  body        TEXT NOT NULL DEFAULT '',
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX buyer_notifications_customer_idx
  ON buyer_notifications(tenant_id, customer_id, created_at DESC);

CREATE TABLE buyer_notification_reads (
  notification_id UUID NOT NULL REFERENCES buyer_notifications(id) ON DELETE CASCADE,
  account_id      UUID NOT NULL REFERENCES customer_accounts(id) ON DELETE CASCADE,
  read_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (notification_id, account_id)
);

CREATE OR REPLACE FUNCTION notify_buyer_order_status() RETURNS trigger AS $$
DECLARE
  status_label TEXT;
BEGIN
  IF TG_OP = 'INSERT' OR (TG_OP = 'UPDATE' AND NEW.status IS DISTINCT FROM OLD.status) THEN
    status_label := initcap(replace(NEW.status, '_', ' '));
    INSERT INTO buyer_notifications (tenant_id, customer_id, order_id, event_key, title, body)
    VALUES (
      NEW.tenant_id,
      NEW.customer_id,
      NEW.id,
      'order.' || NEW.status,
      'Order ' || NEW.order_number || ' · ' || status_label,
      'The status of ' || NEW.order_number || ' is now ' || status_label || '.'
    );
  END IF;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER sales_orders_buyer_notification
  AFTER INSERT OR UPDATE OF status ON sales_orders
  FOR EACH ROW EXECUTE FUNCTION notify_buyer_order_status();
