-- Centralized notification management: global event registry and policies,
-- versioned HTML templates, organization overrides and recipients, separately
-- configurable customer notifications, provider/branding configuration,
-- background delivery queue, audit history and suppressions.

-- ---------------------------------------------------------------------------
-- Templates and version history
-- ---------------------------------------------------------------------------

CREATE TABLE notification_templates (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  key             VARCHAR(100) NOT NULL UNIQUE,
  name            VARCHAR(160) NOT NULL,
  category        VARCHAR(60) NOT NULL DEFAULT 'general',
  event_key       VARCHAR(120),
  subject         VARCHAR(400) NOT NULL,
  html_body       TEXT NOT NULL,
  text_body       TEXT NOT NULL DEFAULT '',
  is_active       BOOLEAN NOT NULL DEFAULT TRUE,
  is_system       BOOLEAN NOT NULL DEFAULT FALSE,
  is_protected    BOOLEAN NOT NULL DEFAULT FALSE,
  customizable    BOOLEAN NOT NULL DEFAULT TRUE,
  current_version INT NOT NULL DEFAULT 1,
  created_by      UUID,
  updated_by      UUID,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER notification_templates_set_updated_at BEFORE UPDATE ON notification_templates
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE notification_template_versions (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  template_id UUID NOT NULL REFERENCES notification_templates(id) ON DELETE CASCADE,
  version     INT NOT NULL,
  subject     VARCHAR(400) NOT NULL,
  html_body   TEXT NOT NULL,
  text_body   TEXT NOT NULL DEFAULT '',
  created_by  UUID,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (template_id, version)
);
CREATE INDEX notification_template_versions_template_idx
  ON notification_template_versions(template_id, version DESC);

-- ---------------------------------------------------------------------------
-- Global event registry / global policies
-- ---------------------------------------------------------------------------

CREATE TABLE notification_events (
  key                       VARCHAR(120) PRIMARY KEY,
  name                      VARCHAR(160) NOT NULL,
  description               TEXT NOT NULL DEFAULT '',
  module                    VARCHAR(60) NOT NULL DEFAULT 'general',
  category                  VARCHAR(60) NOT NULL DEFAULT 'general',
  allowed_channels          JSONB NOT NULL DEFAULT '["in_app","email","sms","whatsapp"]'::jsonb,
  default_channels          JSONB NOT NULL DEFAULT '["in_app"]'::jsonb,
  default_recipient_roles   JSONB NOT NULL DEFAULT '["owner","manager"]'::jsonb,
  default_template_key      VARCHAR(100) REFERENCES notification_templates(key) ON DELETE SET NULL,
  enabled                   BOOLEAN NOT NULL DEFAULT TRUE,
  mandatory                 BOOLEAN NOT NULL DEFAULT FALSE,
  org_customizable          BOOLEAN NOT NULL DEFAULT TRUE,
  customer_supported        BOOLEAN NOT NULL DEFAULT FALSE,
  default_customer_enabled  BOOLEAN NOT NULL DEFAULT FALSE,
  priority                  VARCHAR(10) NOT NULL DEFAULT 'normal'
                            CHECK (priority IN ('urgent','high','normal','low')),
  sort_order                INT NOT NULL DEFAULT 100,
  created_at                TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at                TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER notification_events_set_updated_at BEFORE UPDATE ON notification_events
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE INDEX notification_events_module_idx ON notification_events(module, sort_order);

-- ---------------------------------------------------------------------------
-- Organization configuration
-- ---------------------------------------------------------------------------

CREATE TABLE organization_notification_settings (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  event_key    VARCHAR(120) NOT NULL REFERENCES notification_events(key) ON DELETE CASCADE,
  enabled      BOOLEAN,
  channels     JSONB,
  template_key VARCHAR(100) REFERENCES notification_templates(key) ON DELETE SET NULL,
  recipients_customized BOOLEAN NOT NULL DEFAULT FALSE,
  updated_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, event_key)
);
CREATE INDEX organization_notification_settings_tenant_idx
  ON organization_notification_settings(tenant_id);

CREATE TABLE organization_customer_notifications (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  event_key  VARCHAR(120) NOT NULL REFERENCES notification_events(key) ON DELETE CASCADE,
  enabled    BOOLEAN,
  updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, event_key)
);
CREATE INDEX organization_customer_notifications_tenant_idx
  ON organization_customer_notifications(tenant_id);

CREATE TABLE notification_recipient_rules (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  event_key  VARCHAR(120) NOT NULL REFERENCES notification_events(key) ON DELETE CASCADE,
  role_code  VARCHAR(60) NOT NULL,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, event_key, role_code)
);
CREATE INDEX notification_recipient_rules_tenant_idx
  ON notification_recipient_rules(tenant_id, event_key);

CREATE TABLE notification_recipient_users (
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  event_key  VARCHAR(120) NOT NULL REFERENCES notification_events(key) ON DELETE CASCADE,
  user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, event_key, user_id)
);
CREATE INDEX notification_recipient_users_user_idx
  ON notification_recipient_users(tenant_id, user_id);

-- Optional per-organization template override. It stores only the editable
-- body fragment; protected system layout, branding and legal footer are always
-- applied by the renderer.
CREATE TABLE organization_notification_templates (
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  event_key  VARCHAR(120) NOT NULL REFERENCES notification_events(key) ON DELETE CASCADE,
  subject    VARCHAR(400) NOT NULL,
  html_body  TEXT NOT NULL,
  text_body  TEXT NOT NULL DEFAULT '',
  updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, event_key)
);

-- ---------------------------------------------------------------------------
-- Global provider, branding and delivery settings
-- ---------------------------------------------------------------------------

CREATE TABLE notification_provider_configs (
  provider      VARCHAR(40) PRIMARY KEY CHECK (provider IN ('smtp','mailjet','webhook','whatsapp')),
  enabled       BOOLEAN NOT NULL DEFAULT FALSE,
  config_sealed BYTEA,
  from_name     VARCHAR(160) NOT NULL DEFAULT '',
  from_email    VARCHAR(255) NOT NULL DEFAULT '',
  reply_to      VARCHAR(255) NOT NULL DEFAULT '',
  updated_by    UUID,
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE notification_global_settings (
  key        VARCHAR(100) PRIMARY KEY,
  value      JSONB NOT NULL DEFAULT '{}'::jsonb,
  updated_by UUID,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- Unified background delivery queue (staff external channels + customer email)
-- ---------------------------------------------------------------------------

CREATE TABLE notification_queue (
  id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id           UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  event_key           VARCHAR(120) NOT NULL,
  notification_id     UUID REFERENCES notifications(id) ON DELETE SET NULL,
  channel             VARCHAR(20) NOT NULL CHECK (channel IN ('email','sms','whatsapp','push','in_app')),
  recipient_type      VARCHAR(20) NOT NULL DEFAULT 'user' CHECK (recipient_type IN ('user','customer')),
  recipient_ref       UUID,
  recipient_name      VARCHAR(200) NOT NULL DEFAULT '',
  destination         VARCHAR(255) NOT NULL,
  subject             VARCHAR(400) NOT NULL DEFAULT '',
  html_body           TEXT NOT NULL DEFAULT '',
  text_body           TEXT NOT NULL DEFAULT '',
  payload             JSONB NOT NULL DEFAULT '{}'::jsonb,
  template_key        VARCHAR(100),
  status              VARCHAR(20) NOT NULL DEFAULT 'queued'
                       CHECK (status IN ('queued','processing','sent','failed','dead_letter','cancelled')),
  attempts            INT NOT NULL DEFAULT 0,
  max_attempts        INT NOT NULL DEFAULT 5,
  next_attempt_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  locked_at           TIMESTAMPTZ,
  provider            VARCHAR(40),
  provider_message_id VARCHAR(255),
  last_error          TEXT,
  idempotency_key     VARCHAR(255) NOT NULL UNIQUE,
  sent_at             TIMESTAMPTZ,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX notification_queue_due_idx ON notification_queue(status, next_attempt_at);
CREATE INDEX notification_queue_tenant_idx ON notification_queue(tenant_id, created_at DESC);
CREATE INDEX notification_queue_event_idx ON notification_queue(tenant_id, event_key, created_at DESC);

CREATE TABLE notification_queue_attempts (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  queue_id              UUID NOT NULL REFERENCES notification_queue(id) ON DELETE CASCADE,
  attempt               INT NOT NULL,
  status                VARCHAR(20) NOT NULL,
  provider              VARCHAR(40),
  provider_message_id   VARCHAR(255),
  error_code            VARCHAR(80),
  error_detail_redacted TEXT,
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX notification_queue_attempts_queue_idx
  ON notification_queue_attempts(queue_id, attempt DESC);

CREATE TABLE notification_delivery_attempts (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  delivery_id           UUID NOT NULL REFERENCES notification_deliveries(id) ON DELETE CASCADE,
  attempt               INT NOT NULL,
  status                VARCHAR(20) NOT NULL,
  provider              VARCHAR(40),
  provider_message_id   VARCHAR(255),
  error_code            VARCHAR(80),
  error_detail_redacted TEXT,
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX notification_delivery_attempts_delivery_idx
  ON notification_delivery_attempts(delivery_id, attempt DESC);

-- ---------------------------------------------------------------------------
-- Audit and suppression
-- ---------------------------------------------------------------------------

CREATE TABLE notification_audit_logs (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID REFERENCES tenants(id) ON DELETE CASCADE,
  actor_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  action        VARCHAR(100) NOT NULL,
  entity_type   VARCHAR(80) NOT NULL DEFAULT '',
  entity_id     VARCHAR(160) NOT NULL DEFAULT '',
  before        JSONB,
  after         JSONB,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX notification_audit_logs_global_idx
  ON notification_audit_logs(created_at DESC);
CREATE INDEX notification_audit_logs_tenant_idx
  ON notification_audit_logs(tenant_id, created_at DESC);

CREATE TABLE notification_suppressions (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID REFERENCES tenants(id) ON DELETE CASCADE,
  email      CITEXT NOT NULL,
  reason     VARCHAR(40) NOT NULL DEFAULT 'manual'
              CHECK (reason IN ('unsubscribe','bounce','complaint','manual')),
  notes      TEXT,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE NULLS NOT DISTINCT (tenant_id, email)
);
CREATE INDEX notification_suppressions_email_idx ON notification_suppressions(lower(email));

-- ---------------------------------------------------------------------------
-- Extend existing notification tables without breaking existing rows
-- ---------------------------------------------------------------------------

ALTER TABLE notifications ADD COLUMN link TEXT;
ALTER TABLE notifications ADD COLUMN category VARCHAR(60);
ALTER TABLE notifications ADD COLUMN delivered_in_app BOOLEAN NOT NULL DEFAULT TRUE;
CREATE INDEX notifications_inbox_idx
  ON notifications(tenant_id, recipient_user_id, delivered_in_app, read_at, created_at DESC);

ALTER TABLE notification_deliveries
  ADD COLUMN template_key VARCHAR(100),
  ADD COLUMN rendered_subject VARCHAR(400),
  ADD COLUMN rendered_html TEXT,
  ADD COLUMN rendered_text TEXT;

-- ---------------------------------------------------------------------------
-- Seed rich HTML templates
-- ---------------------------------------------------------------------------

INSERT INTO notification_templates
  (key, name, category, subject, html_body, text_body, is_system, is_protected)
VALUES
('order_update', 'Order update', 'order',
 '{{notification_title}} - Order {{order_number}}',
 $html$<p style="margin:0 0 12px;color:#334155;font-size:15px;line-height:1.6;">{{notification_body}}</p>
<table role="presentation" cellpadding="0" cellspacing="0" width="100%" style="border:1px solid #e2e8f0;border-radius:8px;margin:16px 0;">
  <tr><td style="padding:14px 16px;background:#f8fafc;border-bottom:1px solid #e2e8f0;" colspan="2"><strong style="color:#0f172a;font-size:15px;">Order summary</strong></td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;width:38%;">Order ID</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;font-weight:600;">{{order_number}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Customer</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;">{{customer_name}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Order date</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;">{{order_date}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Delivery date</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;">{{delivery_date}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Status</td><td style="padding:8px 16px;font-size:13px;"><span style="display:inline-block;padding:3px 9px;border-radius:999px;background:#e0f2fe;color:#075985;font-weight:600;">{{order_status}}</span></td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Total</td><td style="padding:8px 16px;color:#0f172a;font-size:14px;font-weight:700;">{{order_total}}</td></tr>
</table>
{{order_items}}
{{action_button}}$html$,
 E'{{notification_title}} - Order {{order_number}}\n\n{{notification_body}}\n\nCustomer: {{customer_name}}\nOrder date: {{order_date}}\nDelivery date: {{delivery_date}}\nStatus: {{order_status}}\nTotal: {{order_total}}\n\n{{order_items_text}}\n{{action_url}}',
 TRUE, FALSE),
('invoice_update', 'Invoice update', 'invoice',
 '{{notification_title}} - Invoice {{invoice_number}}',
 $html$<p style="margin:0 0 12px;color:#334155;font-size:15px;line-height:1.6;">{{notification_body}}</p>
<table role="presentation" cellpadding="0" cellspacing="0" width="100%" style="border:1px solid #e2e8f0;border-radius:8px;margin:16px 0;">
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;width:38%;">Invoice</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;font-weight:600;">{{invoice_number}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Customer</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;">{{customer_name}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Invoice total</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;font-weight:700;">{{order_total}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Due date</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;">{{due_date}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Status</td><td style="padding:8px 16px;font-size:13px;"><span style="display:inline-block;padding:3px 9px;border-radius:999px;background:#e0f2fe;color:#075985;font-weight:600;">{{invoice_status}}</span></td></tr>
</table>
{{action_button}}$html$,
 E'{{notification_title}} - Invoice {{invoice_number}}\n\n{{notification_body}}\n\nCustomer: {{customer_name}}\nTotal: {{order_total}}\nDue: {{due_date}}\nStatus: {{invoice_status}}\n\n{{action_url}}',
 TRUE, FALSE),
('payment_update', 'Payment update', 'payment',
 '{{notification_title}} - {{payment_amount}}',
 $html$<p style="margin:0 0 12px;color:#334155;font-size:15px;line-height:1.6;">{{notification_body}}</p>
<table role="presentation" cellpadding="0" cellspacing="0" width="100%" style="border:1px solid #e2e8f0;border-radius:8px;margin:16px 0;">
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;width:38%;">Customer</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;">{{customer_name}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Amount received</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;font-weight:700;">{{payment_amount}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Payment date</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;">{{payment_date}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Payment status</td><td style="padding:8px 16px;font-size:13px;"><span style="display:inline-block;padding:3px 9px;border-radius:999px;background:#dcfce7;color:#166534;font-weight:600;">{{payment_status}}</span></td></tr>
</table>
{{action_button}}$html$,
 E'{{notification_title}}\n\n{{notification_body}}\n\nCustomer: {{customer_name}}\nAmount: {{payment_amount}}\nDate: {{payment_date}}\nStatus: {{payment_status}}\n\n{{action_url}}',
 TRUE, FALSE),
('production_update', 'Production update', 'production',
 '{{notification_title}} - {{work_order_number}}',
 $html$<p style="margin:0 0 12px;color:#334155;font-size:15px;line-height:1.6;">{{notification_body}}</p>
<table role="presentation" cellpadding="0" cellspacing="0" width="100%" style="border:1px solid #e2e8f0;border-radius:8px;margin:16px 0;">
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;width:38%;">Work order</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;font-weight:600;">{{work_order_number}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Order</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;">{{order_number}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Quantity</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;">{{quantity}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Status</td><td style="padding:8px 16px;font-size:13px;"><span style="display:inline-block;padding:3px 9px;border-radius:999px;background:#ede9fe;color:#5b21b6;font-weight:600;">{{order_status}}</span></td></tr>
</table>
{{action_button}}$html$,
 E'{{notification_title}}\n\n{{notification_body}}\n\nWork order: {{work_order_number}}\nOrder: {{order_number}}\nQuantity: {{quantity}}\n\n{{action_url}}',
 TRUE, FALSE),
('inventory_alert', 'Inventory alert', 'inventory',
 '{{notification_title}} - {{material_name}}',
 $html$<p style="margin:0 0 12px;color:#334155;font-size:15px;line-height:1.6;">{{notification_body}}</p>
<table role="presentation" cellpadding="0" cellspacing="0" width="100%" style="border:1px solid #e2e8f0;border-radius:8px;margin:16px 0;">
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;width:38%;">Item</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;font-weight:600;">{{material_name}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Quantity</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;">{{quantity}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Priority</td><td style="padding:8px 16px;font-size:13px;"><span style="display:inline-block;padding:3px 9px;border-radius:999px;background:#fee2e2;color:#991b1b;font-weight:600;">{{priority}}</span></td></tr>
</table>
{{action_button}}$html$,
 E'{{notification_title}}\n\n{{notification_body}}\n\nItem: {{material_name}}\nQuantity: {{quantity}}\n\n{{action_url}}',
 TRUE, FALSE),
('customer_welcome', 'Customer welcome', 'customer',
 '{{notification_title}} - {{customer_name}}',
 $html$<p style="margin:0 0 12px;color:#334155;font-size:15px;line-height:1.6;">{{notification_body}}</p>
<table role="presentation" cellpadding="0" cellspacing="0" width="100%" style="border:1px solid #e2e8f0;border-radius:8px;margin:16px 0;">
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;width:38%;">Customer</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;font-weight:600;">{{customer_name}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Email</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;">{{customer_email}}</td></tr>
</table>
{{action_button}}$html$,
 E'{{notification_title}}\n\n{{notification_body}}\n\nCustomer: {{customer_name}}\nEmail: {{customer_email}}\n\n{{action_url}}',
 TRUE, FALSE),
('dispatch_update', 'Dispatch update', 'dispatch',
 '{{notification_title}} - Order {{order_number}}',
 $html$<p style="margin:0 0 12px;color:#334155;font-size:15px;line-height:1.6;">{{notification_body}}</p>
<table role="presentation" cellpadding="0" cellspacing="0" width="100%" style="border:1px solid #e2e8f0;border-radius:8px;margin:16px 0;">
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;width:38%;">Order</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;font-weight:600;">{{order_number}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Customer</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;">{{customer_name}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Delivery date</td><td style="padding:8px 16px;color:#0f172a;font-size:13px;">{{delivery_date}}</td></tr>
  <tr><td style="padding:8px 16px;color:#64748b;font-size:13px;">Status</td><td style="padding:8px 16px;font-size:13px;"><span style="display:inline-block;padding:3px 9px;border-radius:999px;background:#e0f2fe;color:#075985;font-weight:600;">{{order_status}}</span></td></tr>
</table>
{{action_button}}$html$,
 E'{{notification_title}}\n\n{{notification_body}}\n\nOrder: {{order_number}}\nCustomer: {{customer_name}}\nDelivery date: {{delivery_date}}\n\n{{action_url}}',
 TRUE, FALSE),
('generic_update', 'Generic notification', 'general',
 '{{notification_title}}',
 $html$<p style="margin:0 0 12px;color:#334155;font-size:15px;line-height:1.6;">{{notification_body}}</p>
<p style="margin:0;color:#64748b;font-size:13px;line-height:1.6;">{{event_description}}</p>
{{action_button}}$html$,
 E'{{notification_title}}\n\n{{notification_body}}\n\n{{action_url}}',
 TRUE, FALSE);

INSERT INTO notification_template_versions (template_id, version, subject, html_body, text_body, created_by)
SELECT id, 1, subject, html_body, text_body, NULL FROM notification_templates;

-- ---------------------------------------------------------------------------
-- Seed registry and global policies for events backed by real triggers
-- ---------------------------------------------------------------------------

INSERT INTO notification_events
  (key, name, description, module, category, default_channels, default_recipient_roles,
   default_template_key, enabled, mandatory, org_customizable, customer_supported,
   default_customer_enabled, priority, sort_order)
VALUES
('order.created', 'Order created', 'A new sales order has been created.', 'Orders', 'order', '["in_app"]', '["owner","manager"]', 'order_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'normal', 10),
('order.revised', 'Order updated', 'An order was revised or its details changed.', 'Orders', 'order', '["in_app"]', '["owner","manager"]', 'order_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'normal', 20),
('order.cancelled', 'Order cancelled', 'An order was cancelled and reconciled.', 'Orders', 'order', '["in_app"]', '["owner","manager"]', 'order_update', TRUE, TRUE, FALSE, TRUE, FALSE, 'high', 30),
('order.delivery_date_changed', 'Order delivery date changed', 'The promised delivery date changed.', 'Orders', 'order', '["in_app"]', '["owner","manager"]', 'order_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'normal', 40),
('customer.created', 'Customer created', 'A customer account was added.', 'Customers', 'customer', '["in_app"]', '["owner","manager"]', 'customer_welcome', TRUE, FALSE, TRUE, FALSE, FALSE, 'normal', 50),
('customer.updated', 'Customer updated', 'Customer details were updated.', 'Customers', 'customer', '["in_app"]', '["owner","manager"]', 'customer_welcome', TRUE, FALSE, TRUE, FALSE, FALSE, 'low', 60),
('production.work_order.released', 'Work order released', 'A work order was released to production.', 'Production', 'production', '["in_app"]', '["owner","manager"]', 'production_update', TRUE, FALSE, TRUE, FALSE, FALSE, 'normal', 70),
('production.work_order.completed', 'Work order completed', 'A work order completed production.', 'Production', 'production', '["in_app"]', '["owner","manager"]', 'production_update', TRUE, FALSE, TRUE, FALSE, FALSE, 'normal', 80),
('production.entry_posted', 'Production entry posted', 'Daily production output was recorded.', 'Production', 'production', '["in_app"]', '["owner","manager"]', 'production_update', TRUE, FALSE, TRUE, FALSE, FALSE, 'normal', 90),
('production.stage_handoff', 'Production stage handoff', 'A production stage handed work to the next stage.', 'Production', 'production', '["in_app"]', '["owner","manager"]', 'production_update', TRUE, FALSE, TRUE, FALSE, FALSE, 'normal', 95),
('goods_receipt.posted', 'Goods receipt posted', 'Received material was posted to inventory.', 'Inventory', 'inventory', '["in_app"]', '["owner","manager"]', 'inventory_alert', TRUE, FALSE, TRUE, FALSE, FALSE, 'normal', 100),
('inventory.production_consumed', 'Material consumed', 'Material was consumed by production.', 'Inventory', 'inventory', '["in_app"]', '["owner","manager"]', 'inventory_alert', TRUE, FALSE, TRUE, FALSE, FALSE, 'low', 118),
('invoice.created', 'Invoice created', 'A draft sales invoice was created.', 'Billing', 'invoice', '["in_app"]', '["owner","manager"]', 'invoice_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'normal', 120),
('invoice.issued', 'Invoice issued', 'An invoice was issued to a customer.', 'Billing', 'invoice', '["in_app"]', '["owner","manager","accountant"]', 'invoice_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'normal', 130),
('payment.received', 'Payment received', 'A customer receipt was posted.', 'Billing', 'payment', '["in_app"]', '["owner","manager","accountant"]', 'payment_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'normal', 140),
('payment.advance_applied', 'Advance applied', 'A customer advance was applied to an invoice.', 'Billing', 'payment', '["in_app"]', '["owner","manager","accountant"]', 'payment_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'normal', 145),
('payment.refund.requested', 'Refund requested', 'A customer refund was requested.', 'Billing', 'payment', '["in_app"]', '["owner","manager","accountant"]', 'payment_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'high', 148),
('expense.submitted', 'Expense submitted', 'An expense is awaiting approval.', 'Expenses', 'expense', '["in_app"]', '["owner","manager"]', 'generic_update', TRUE, FALSE, TRUE, FALSE, FALSE, 'normal', 150),
('expense.approved', 'Expense approved', 'An expense was approved.', 'Expenses', 'expense', '["in_app"]', '["owner","manager","accountant"]', 'generic_update', TRUE, FALSE, TRUE, FALSE, FALSE, 'normal', 155),
('expense.posted', 'Expense posted', 'An expense was posted to the ledger.', 'Expenses', 'expense', '["in_app"]', '["owner","manager","accountant"]', 'generic_update', TRUE, FALSE, TRUE, FALSE, FALSE, 'low', 160),
('qc.passed', 'QC inspection passed', 'A quality inspection passed.', 'Quality', 'quality', '["in_app"]', '["owner","manager"]', 'generic_update', TRUE, FALSE, TRUE, FALSE, FALSE, 'normal', 170),
('qc.failed', 'QC inspection failed', 'A quality inspection recorded failed quantities.', 'Quality', 'quality', '["in_app"]', '["owner","manager"]', 'generic_update', TRUE, TRUE, FALSE, FALSE, FALSE, 'urgent', 180),
('customer.return.posted', 'Customer return posted', 'A customer return was inspected and posted.', 'Quality', 'customer', '["in_app"]', '["owner","manager","accountant"]', 'generic_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'normal', 190),
('machine.breakdown', 'Machine breakdown', 'A machine was reported as broken down.', 'Machines', 'machine', '["in_app"]', '["owner","manager"]', 'generic_update', TRUE, TRUE, FALSE, FALSE, FALSE, 'urgent', 200),
('dispatch.created', 'Delivery planned', 'A new delivery was planned for an order.', 'Dispatch', 'dispatch', '["in_app"]', '["owner","manager"]', 'dispatch_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'normal', 210),
('delivery.confirmed', 'Delivery confirmed', 'A delivery was confirmed with proof of delivery.', 'Dispatch', 'dispatch', '["in_app"]', '["owner","manager"]', 'dispatch_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'normal', 220),
('delivery.courier_booked', 'Courier booked', 'A courier was booked for a delivery.', 'Dispatch', 'dispatch', '["in_app"]', '["owner","manager"]', 'dispatch_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'normal', 225),
('support.ticket.created', 'Support ticket created', 'A support ticket was opened.', 'Support', 'tenant', '["in_app"]', '["owner","manager"]', 'generic_update', TRUE, FALSE, TRUE, FALSE, FALSE, 'normal', 230),
('support.ticket.replied', 'Support ticket replied', 'A support ticket received a reply.', 'Support', 'tenant', '["in_app"]', '["owner","manager"]', 'generic_update', TRUE, FALSE, TRUE, FALSE, FALSE, 'normal', 235),
('tenant.onboarding.completed', 'Onboarding completed', 'Workspace onboarding was completed.', 'Workspace', 'tenant', '["in_app"]', '["owner","manager"]', 'generic_update', TRUE, FALSE, TRUE, FALSE, FALSE, 'normal', 240),
('tenant.subscription_changed', 'Subscription changed', 'The workspace subscription changed.', 'Workspace', 'tenant', '["in_app"]', '["owner","manager"]', 'generic_update', TRUE, TRUE, FALSE, FALSE, FALSE, 'high', 250),
('user.invited', 'User invited', 'A user was invited to the workspace.', 'Workspace', 'tenant', '["in_app"]', '["owner","manager"]', 'generic_update', TRUE, FALSE, TRUE, FALSE, FALSE, 'low', 260),
('order.received.inbound', 'Inbound order received', 'An order was received through an inbound channel.', 'Orders', 'order', '["in_app"]', '["owner","manager"]', 'order_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'normal', 15),
('order.reordered', 'Order reordered', 'A customer reordered a previous order.', 'Orders', 'order', '["in_app"]', '["owner","manager"]', 'order_update', TRUE, FALSE, TRUE, TRUE, FALSE, 'normal', 25)
ON CONFLICT (key) DO NOTHING;

-- ---------------------------------------------------------------------------
-- Default global branding and delivery limits
-- ---------------------------------------------------------------------------

INSERT INTO notification_global_settings (key, value) VALUES
('branding', '{"brand_name":"Sewio","accent_color":"#0f766e","logo_url":"","footer_text":"This is an automated operational notification from Sewio.","support_email":""}'::jsonb),
('delivery', '{"rate_limit_per_minute":60,"max_attempts":5,"backoff_seconds":60,"max_backoff_seconds":1800}'::jsonb)
ON CONFLICT (key) DO NOTHING;
