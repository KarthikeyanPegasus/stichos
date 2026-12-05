-- Trust pack: subprocessors, DPA acceptance and data-subject requests.

CREATE TABLE subprocessors (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  code        VARCHAR(60) NOT NULL UNIQUE,
  name        VARCHAR(160) NOT NULL,
  category    VARCHAR(60) NOT NULL,
  purpose     TEXT NOT NULL,
  location    VARCHAR(120) NOT NULL DEFAULT 'India',
  website     TEXT,
  dpa_url     TEXT,
  status      VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','planned','retired')),
  sort_order  INT NOT NULL DEFAULT 0,
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO subprocessors (code, name, category, purpose, location, website, dpa_url, status, sort_order) VALUES
  ('hosting', 'Cloud hosting provider (operator selected)', 'infrastructure', 'Runs the application servers and network edge.', 'Configured by operator', NULL, NULL, 'active', 10),
  ('database', 'Managed PostgreSQL provider (operator selected)', 'infrastructure', 'Stores tenant business data, audit logs and backups.', 'Configured by operator', NULL, NULL, 'active', 20),
  ('object_storage', 'Object storage / CDN (operator selected)', 'infrastructure', 'Stores uploaded documents, logos and storefront media.', 'Configured by operator', NULL, NULL, 'planned', 30),
  ('email', 'Transactional email provider (SMTP)', 'communications', 'Delivers buyer portal invites, password resets, order updates and support notices.', 'Configured by operator', NULL, NULL, 'active', 40),
  ('payments_razorpay', 'Razorpay', 'payments', 'Collects subscription and buyer payments when connected by the tenant.', 'India', 'https://razorpay.com', 'https://razorpay.com/privacy/', 'active', 50),
  ('payments_stripe', 'Stripe', 'payments', 'Collects subscription and buyer payments when connected by the tenant.', 'Global', 'https://stripe.com', 'https://stripe.com/legal/dpa', 'active', 60),
  ('payments_paypal', 'PayPal', 'payments', 'Collects subscription and buyer payments when connected by the tenant.', 'Global', 'https://paypal.com', 'https://www.paypal.com/legalhub/home', 'active', 70),
  ('whatsapp', 'WhatsApp Business API provider (optional)', 'communications', 'Sends order and support notifications when configured.', 'Configured by operator', NULL, NULL, 'planned', 80),
  ('sms', 'SMS gateway (optional)', 'communications', 'Sends OTP and order notifications when configured.', 'Configured by operator', NULL, NULL, 'planned', 90),
  ('error_monitoring', 'Error monitoring provider (optional)', 'operations', 'Receives scrubbed application errors and traces without request bodies.', 'Configured by operator', NULL, NULL, 'planned', 100)
ON CONFLICT (code) DO NOTHING;

CREATE TABLE tenant_dpa_acceptances (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  version        VARCHAR(40) NOT NULL,
  accepted_by    UUID REFERENCES users(id) ON DELETE SET NULL,
  signatory_name VARCHAR(160) NOT NULL,
  signatory_email VARCHAR(320) NOT NULL,
  ip_hash        TEXT,
  accepted_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, version)
);

CREATE TABLE data_subject_requests (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  request_number VARCHAR(40) NOT NULL,
  subject_type   VARCHAR(30) NOT NULL
                 CHECK (subject_type IN ('customer','buyer_account','worker','staff_user')),
  subject_id     UUID NOT NULL,
  request_type   VARCHAR(20) NOT NULL
                 CHECK (request_type IN ('export','delete','anonymise')),
  status         VARCHAR(20) NOT NULL DEFAULT 'pending'
                 CHECK (status IN ('pending','completed','rejected')),
  reason         TEXT NOT NULL,
  result         JSONB,
  error_message  TEXT,
  requested_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  completed_by   UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  completed_at   TIMESTAMPTZ,
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, request_number),
  UNIQUE (tenant_id, id)
);
CREATE INDEX data_subject_requests_tenant_idx ON data_subject_requests(tenant_id, created_at DESC);

INSERT INTO permissions (code, module, action, description) VALUES
  ('privacy.view', 'privacy', 'view', 'View compliance posture, subprocessors and data-subject requests'),
  ('privacy.manage', 'privacy', 'manage', 'Accept DPAs and execute data-subject requests')
ON CONFLICT (code) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
CROSS JOIN permissions p
WHERE r.code IN ('owner','manager') AND p.code LIKE 'privacy.%'
ON CONFLICT DO NOTHING;
