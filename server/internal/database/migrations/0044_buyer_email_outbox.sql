-- Buyer email outbox and templates for resets, invitations and order status.

CREATE TABLE buyer_email_outbox (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  customer_id     UUID,
  to_email        CITEXT NOT NULL,
  template_key    VARCHAR(80) NOT NULL,
  payload         JSONB NOT NULL DEFAULT '{}'::jsonb,
  status          VARCHAR(20) NOT NULL DEFAULT 'queued'
                  CHECK (status IN ('queued','sent','failed')),
  attempts        INT NOT NULL DEFAULT 0,
  next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  sent_at         TIMESTAMPTZ,
  last_error      TEXT,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX buyer_email_outbox_due_idx ON buyer_email_outbox(status, next_attempt_at);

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

    INSERT INTO buyer_email_outbox (tenant_id, customer_id, to_email, template_key, payload)
    SELECT NEW.tenant_id, NEW.customer_id, c.email, 'buyer.order_status',
           jsonb_build_object(
             'order_number', NEW.order_number,
             'status', NEW.status,
             'supplier', COALESCE(bp.business_name, t.display_name),
             'slug', t.slug
           )
    FROM customers c
    JOIN tenants t ON t.id = c.tenant_id
    LEFT JOIN tenant_business_profiles bp ON bp.tenant_id = t.id
    WHERE c.tenant_id = NEW.tenant_id AND c.id = NEW.customer_id AND c.email IS NOT NULL;
  END IF;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
