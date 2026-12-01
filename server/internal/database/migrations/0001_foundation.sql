-- Sewio foundation schema (Release A)
-- Multi-tenant shared-schema model with tenant_id on every tenant-owned row.
-- See docs/DATABASE_SCHEMA_SPECIFICATION.md.

CREATE EXTENSION IF NOT EXISTS citext;
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger AS $$
BEGIN
  NEW.updated_at = now();
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- ---------------------------------------------------------------------------
-- Platform / tenancy
-- ---------------------------------------------------------------------------

CREATE TABLE tenants (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  slug             CITEXT NOT NULL UNIQUE,
  legal_name       VARCHAR(200) NOT NULL,
  display_name     VARCHAR(200) NOT NULL,
  status           VARCHAR(24) NOT NULL DEFAULT 'trial'
                   CHECK (status IN ('pending_setup','trial','active','past_due','suspended','closed')),
  default_currency CHAR(3) NOT NULL DEFAULT 'INR',
  timezone         VARCHAR(64) NOT NULL DEFAULT 'Asia/Kolkata',
  locale           VARCHAR(16) NOT NULL DEFAULT 'en-IN',
  settings         JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX tenants_status_idx ON tenants(status);
CREATE TRIGGER tenants_set_updated_at BEFORE UPDATE ON tenants
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE users (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email             CITEXT NOT NULL UNIQUE,
  phone             VARCHAR(32),
  display_name      VARCHAR(160) NOT NULL,
  password_hash     TEXT,
  avatar_url        TEXT,
  status            VARCHAR(20) NOT NULL DEFAULT 'active'
                    CHECK (status IN ('active','invited','disabled')),
  email_verified_at TIMESTAMPTZ,
  last_login_at     TIMESTAMPTZ,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER users_set_updated_at BEFORE UPDATE ON users
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE oauth_accounts (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  provider          VARCHAR(40) NOT NULL,
  provider_subject  VARCHAR(255) NOT NULL,
  email             CITEXT,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (provider, provider_subject)
);
CREATE INDEX oauth_accounts_user_idx ON oauth_accounts(user_id);

CREATE TABLE oauth_states (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  state_hash    TEXT NOT NULL UNIQUE,
  code_verifier TEXT NOT NULL,
  intent        VARCHAR(32) NOT NULL DEFAULT 'login',
  business_name VARCHAR(200),
  redirect_path TEXT,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at    TIMESTAMPTZ NOT NULL,
  consumed_at   TIMESTAMPTZ
);
CREATE INDEX oauth_states_expires_idx ON oauth_states(expires_at);

CREATE TABLE sessions (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash       TEXT NOT NULL UNIQUE,
  active_tenant_id UUID REFERENCES tenants(id) ON DELETE SET NULL,
  user_agent       TEXT,
  ip_hash          TEXT,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_seen_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at       TIMESTAMPTZ NOT NULL,
  revoked_at       TIMESTAMPTZ
);
CREATE INDEX sessions_user_idx ON sessions(user_id);
CREATE INDEX sessions_active_idx ON sessions(expires_at) WHERE revoked_at IS NULL;

CREATE TABLE tenant_memberships (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  status     VARCHAR(20) NOT NULL DEFAULT 'active'
             CHECK (status IN ('active','invited','suspended')),
  joined_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, user_id)
);
CREATE INDEX tenant_memberships_user_idx ON tenant_memberships(user_id, status);

-- ---------------------------------------------------------------------------
-- RBAC
-- ---------------------------------------------------------------------------

CREATE TABLE permissions (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  code        VARCHAR(120) NOT NULL UNIQUE,
  module      VARCHAR(60) NOT NULL,
  action      VARCHAR(40) NOT NULL,
  description TEXT NOT NULL DEFAULT ''
);

CREATE TABLE roles (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code        VARCHAR(60) NOT NULL,
  name        VARCHAR(120) NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  is_system   BOOLEAN NOT NULL DEFAULT FALSE,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code)
);

CREATE TABLE role_permissions (
  role_id       UUID NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
  permission_id UUID NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
  PRIMARY KEY (role_id, permission_id)
);

CREATE TABLE membership_roles (
  membership_id UUID NOT NULL REFERENCES tenant_memberships(id) ON DELETE CASCADE,
  role_id       UUID NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
  PRIMARY KEY (membership_id, role_id)
);

CREATE TABLE invitations (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  email       CITEXT NOT NULL,
  role_ids    JSONB NOT NULL DEFAULT '[]'::jsonb,
  token_hash  TEXT NOT NULL UNIQUE,
  status      VARCHAR(20) NOT NULL DEFAULT 'pending'
              CHECK (status IN ('pending','accepted','revoked','expired')),
  expires_at  TIMESTAMPTZ NOT NULL,
  accepted_at TIMESTAMPTZ,
  created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX invitations_tenant_email_idx ON invitations(tenant_id, email, status);

-- ---------------------------------------------------------------------------
-- Tenant configuration / onboarding
-- ---------------------------------------------------------------------------

CREATE TABLE tenant_business_profiles (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id             UUID NOT NULL UNIQUE REFERENCES tenants(id) ON DELETE CASCADE,
  business_name         VARCHAR(200) NOT NULL,
  legal_name            VARCHAR(200),
  business_type         VARCHAR(40) NOT NULL DEFAULT 'manufacturing'
                        CHECK (business_type IN ('manufacturing','job_work','trading','mixed')),
  phone                 VARCHAR(32),
  email                 CITEXT,
  website               VARCHAR(255),
  gstin                 VARCHAR(15),
  pan                   VARCHAR(10),
  logo_object_key       TEXT,
  address_json          JSONB NOT NULL DEFAULT '{}'::jsonb,
  bank_details_json     JSONB NOT NULL DEFAULT '{}'::jsonb,
  invoice_footer        TEXT,
  default_tax_profile_id UUID,
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER tenant_business_profiles_set_updated_at BEFORE UPDATE ON tenant_business_profiles
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE tenant_locations (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code          VARCHAR(40) NOT NULL,
  name          VARCHAR(160) NOT NULL,
  location_type VARCHAR(40) NOT NULL DEFAULT 'workshop',
  address_json  JSONB NOT NULL DEFAULT '{}'::jsonb,
  is_default    BOOLEAN NOT NULL DEFAULT FALSE,
  status        VARCHAR(20) NOT NULL DEFAULT 'active'
                CHECK (status IN ('active','inactive')),
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code)
);
CREATE TRIGGER tenant_locations_set_updated_at BEFORE UPDATE ON tenant_locations
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE tenant_settings (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  key        VARCHAR(120) NOT NULL,
  value      JSONB NOT NULL,
  updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, key)
);

CREATE TABLE onboarding_progress (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL UNIQUE REFERENCES tenants(id) ON DELETE CASCADE,
  status       VARCHAR(24) NOT NULL DEFAULT 'not_started'
               CHECK (status IN ('not_started','in_progress','completed')),
  steps        JSONB NOT NULL DEFAULT '{}'::jsonb,
  completed_at TIMESTAMPTZ,
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER onboarding_progress_set_updated_at BEFORE UPDATE ON onboarding_progress
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE document_sequences (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  document_type VARCHAR(40) NOT NULL,
  prefix       VARCHAR(20) NOT NULL DEFAULT '',
  suffix       VARCHAR(20) NOT NULL DEFAULT '',
  fiscal_period VARCHAR(20) NOT NULL DEFAULT '',
  next_number  BIGINT NOT NULL DEFAULT 1,
  padding      INT NOT NULL DEFAULT 5,
  reset_policy VARCHAR(20) NOT NULL DEFAULT 'never',
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, document_type, fiscal_period)
);

-- ---------------------------------------------------------------------------
-- CRM (first vertical slice)
-- ---------------------------------------------------------------------------

CREATE TABLE customers (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code               VARCHAR(40) NOT NULL,
  name               VARCHAR(200) NOT NULL,
  customer_type      VARCHAR(40) NOT NULL DEFAULT 'business'
                     CHECK (customer_type IN ('business','person')),
  phone              VARCHAR(32),
  email              CITEXT,
  gstin              VARCHAR(15),
  status             VARCHAR(20) NOT NULL DEFAULT 'active'
                     CHECK (status IN ('active','inactive')),
  credit_limit       NUMERIC(19,4),
  payment_terms_days INT NOT NULL DEFAULT 0,
  default_currency   CHAR(3) NOT NULL DEFAULT 'INR',
  notes              TEXT,
  created_by         UUID REFERENCES users(id) ON DELETE SET NULL,
  updated_by         UUID REFERENCES users(id) ON DELETE SET NULL,
  version            INT NOT NULL DEFAULT 1,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, code),
  UNIQUE (tenant_id, id)
);
CREATE INDEX customers_tenant_name_idx ON customers(tenant_id, name);
CREATE INDEX customers_tenant_phone_idx ON customers(tenant_id, phone);
CREATE INDEX customers_tenant_gstin_idx ON customers(tenant_id, gstin);
CREATE INDEX customers_tenant_created_idx ON customers(tenant_id, created_at DESC, id DESC);
CREATE TRIGGER customers_set_updated_at BEFORE UPDATE ON customers
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE customer_addresses (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  customer_id  UUID NOT NULL,
  address_type VARCHAR(20) NOT NULL DEFAULT 'billing'
               CHECK (address_type IN ('billing','shipping','other')),
  label        VARCHAR(80),
  line1        VARCHAR(255) NOT NULL,
  line2        VARCHAR(255),
  city         VARCHAR(120),
  state_code   VARCHAR(40),
  postal_code  VARCHAR(20),
  country_code CHAR(2) NOT NULL DEFAULT 'IN',
  is_default   BOOLEAN NOT NULL DEFAULT FALSE,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id) ON DELETE CASCADE
);

CREATE TABLE customer_contacts (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  customer_id UUID NOT NULL,
  name        VARCHAR(160) NOT NULL,
  designation VARCHAR(120),
  phone       VARCHAR(32),
  email       CITEXT,
  is_primary  BOOLEAN NOT NULL DEFAULT FALSE,
  notes       TEXT,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id) ON DELETE CASCADE
);

-- ---------------------------------------------------------------------------
-- Platform services
-- ---------------------------------------------------------------------------

CREATE TABLE audit_logs (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID REFERENCES tenants(id) ON DELETE SET NULL,
  actor_user_id  UUID REFERENCES users(id) ON DELETE SET NULL,
  action         VARCHAR(120) NOT NULL,
  entity_type    VARCHAR(80) NOT NULL,
  entity_id      UUID,
  before_json    JSONB,
  after_json     JSONB,
  reason         TEXT,
  correlation_id VARCHAR(80),
  ip_hash        TEXT,
  metadata       JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX audit_logs_tenant_entity_idx ON audit_logs(tenant_id, entity_type, entity_id, created_at DESC);
CREATE INDEX audit_logs_actor_idx ON audit_logs(actor_user_id, created_at DESC);

CREATE TABLE outbox_events (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  event_key      VARCHAR(120) NOT NULL,
  aggregate_type VARCHAR(80) NOT NULL,
  aggregate_id   UUID NOT NULL,
  payload        JSONB NOT NULL DEFAULT '{}'::jsonb,
  occurred_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  published_at   TIMESTAMPTZ,
  attempts       INT NOT NULL DEFAULT 0,
  next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  status         VARCHAR(20) NOT NULL DEFAULT 'pending'
                 CHECK (status IN ('pending','processing','published','failed'))
);
CREATE INDEX outbox_events_pending_idx ON outbox_events(status, next_attempt_at);

-- ---------------------------------------------------------------------------
-- Seed permission catalogue
-- ---------------------------------------------------------------------------

INSERT INTO permissions (code, module, action, description)
SELECT m.module || '.' || a.action, m.module, a.action, initcap(m.module) || ' ' || a.action
FROM (VALUES
  ('customers'), ('suppliers'), ('products'), ('materials'), ('orders'),
  ('quotations'), ('production'), ('inventory'), ('procurement'), ('workforce'),
  ('machines'), ('quality'), ('dispatch'), ('billing'), ('expenses'), ('calendar')
) AS m(module)
CROSS JOIN (VALUES ('view'), ('create'), ('edit'), ('delete'), ('export')) AS a(action)
ON CONFLICT (code) DO NOTHING;

INSERT INTO permissions (code, module, action, description) VALUES
  ('reports.view', 'reports', 'view', 'View reports'),
  ('reports.export', 'reports', 'export', 'Export reports'),
  ('dashboard.view', 'dashboard', 'view', 'View dashboard'),
  ('notifications.view', 'notifications', 'view', 'View notifications'),
  ('notifications.edit', 'notifications', 'edit', 'Manage notification preferences'),
  ('audit.view', 'audit', 'view', 'View audit log'),
  ('audit.export', 'audit', 'export', 'Export audit log'),
  ('settings.view', 'settings', 'view', 'View settings'),
  ('settings.manage', 'settings', 'manage', 'Manage tenant settings'),
  ('users.view', 'users', 'view', 'View users'),
  ('users.create', 'users', 'create', 'Invite users'),
  ('users.edit', 'users', 'edit', 'Edit users'),
  ('users.delete', 'users', 'delete', 'Remove users'),
  ('users.manage', 'users', 'manage', 'Manage roles and users'),
  ('onboarding.view', 'onboarding', 'view', 'View onboarding'),
  ('onboarding.manage', 'onboarding', 'manage', 'Manage onboarding'),
  ('orders.approve', 'orders', 'approve', 'Approve orders'),
  ('billing.post', 'billing', 'post', 'Post invoices and receipts'),
  ('billing.approve', 'billing', 'approve', 'Approve billing adjustments'),
  ('billing.void', 'billing', 'void', 'Void invoices'),
  ('inventory.post', 'inventory', 'post', 'Post stock transactions'),
  ('inventory.approve', 'inventory', 'approve', 'Approve stock adjustments'),
  ('procurement.approve', 'procurement', 'approve', 'Approve purchase orders'),
  ('procurement.post', 'procurement', 'post', 'Post goods receipts'),
  ('expenses.approve', 'expenses', 'approve', 'Approve expenses'),
  ('expenses.post', 'expenses', 'post', 'Post expenses')
ON CONFLICT (code) DO NOTHING;
