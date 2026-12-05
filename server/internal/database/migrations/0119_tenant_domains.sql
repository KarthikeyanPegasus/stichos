-- Tenant custom domains and sender identities.

CREATE TABLE tenant_domains (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  domain             CITEXT NOT NULL UNIQUE,
  purpose            VARCHAR(20) NOT NULL DEFAULT 'storefront'
                     CHECK (purpose IN ('admin','storefront','portal')),
  verification_token VARCHAR(80) NOT NULL,
  status             VARCHAR(20) NOT NULL DEFAULT 'pending'
                     CHECK (status IN ('pending','verified','failed')),
  ssl_status         VARCHAR(20) NOT NULL DEFAULT 'pending'
                     CHECK (ssl_status IN ('pending','active','error')),
  last_checked_at    TIMESTAMPTZ,
  verified_at        TIMESTAMPTZ,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX tenant_domains_tenant_idx ON tenant_domains(tenant_id, created_at DESC);

CREATE TABLE tenant_sender_identities (
  tenant_id          UUID PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
  from_name          VARCHAR(160) NOT NULL,
  from_email         CITEXT NOT NULL,
  reply_to           CITEXT,
  verification_token VARCHAR(80) NOT NULL,
  status             VARCHAR(20) NOT NULL DEFAULT 'pending'
                     CHECK (status IN ('pending','verified','failed')),
  last_checked_at    TIMESTAMPTZ,
  verified_at        TIMESTAMPTZ,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
