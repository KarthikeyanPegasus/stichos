-- Reseller and affiliate partners, referral attribution and commissions.

CREATE TABLE partners (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  code             VARCHAR(40) NOT NULL UNIQUE,
  name             VARCHAR(160) NOT NULL,
  contact_name     VARCHAR(160),
  email            CITEXT,
  partner_type     VARCHAR(20) NOT NULL DEFAULT 'affiliate'
                   CHECK (partner_type IN ('reseller','affiliate')),
  commission_type  VARCHAR(10) NOT NULL DEFAULT 'percent'
                   CHECK (commission_type IN ('percent','fixed')),
  commission_value NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (commission_value >= 0),
  status           VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  notes            TEXT,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX partners_status_idx ON partners(status, name);

ALTER TABLE tenants
  ADD COLUMN referred_by_partner_id UUID REFERENCES partners(id) ON DELETE SET NULL;
CREATE INDEX tenants_partner_idx ON tenants(referred_by_partner_id);

CREATE TABLE partner_referrals (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  partner_id    UUID NOT NULL REFERENCES partners(id) ON DELETE CASCADE,
  tenant_id     UUID NOT NULL UNIQUE REFERENCES tenants(id) ON DELETE CASCADE,
  referral_code VARCHAR(40) NOT NULL,
  attributed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX partner_referrals_partner_idx ON partner_referrals(partner_id, attributed_at DESC);

CREATE TABLE partner_settlements (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  settlement_number VARCHAR(40) NOT NULL UNIQUE,
  partner_id       UUID NOT NULL REFERENCES partners(id) ON DELETE CASCADE,
  period_start     DATE NOT NULL,
  period_end       DATE NOT NULL,
  commission_total NUMERIC(19,4) NOT NULL DEFAULT 0,
  currency         CHAR(3) NOT NULL DEFAULT 'INR',
  status           VARCHAR(20) NOT NULL DEFAULT 'draft'
                   CHECK (status IN ('draft','approved','paid','cancelled')),
  notes            TEXT,
  approved_at      TIMESTAMPTZ,
  paid_at          TIMESTAMPTZ,
  created_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (period_end >= period_start)
);
CREATE INDEX partner_settlements_partner_idx ON partner_settlements(partner_id, period_start DESC);

CREATE TABLE partner_commissions (
  id                     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  partner_id             UUID NOT NULL REFERENCES partners(id) ON DELETE CASCADE,
  tenant_id              UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  subscription_invoice_id UUID NOT NULL UNIQUE REFERENCES subscription_invoices(id) ON DELETE CASCADE,
  base_amount            NUMERIC(19,4) NOT NULL DEFAULT 0,
  commission_amount      NUMERIC(19,4) NOT NULL DEFAULT 0,
  currency               CHAR(3) NOT NULL DEFAULT 'INR',
  status                 VARCHAR(20) NOT NULL DEFAULT 'pending'
                         CHECK (status IN ('pending','approved','paid','void')),
  earned_at              DATE NOT NULL DEFAULT CURRENT_DATE,
  settlement_id          UUID REFERENCES partner_settlements(id) ON DELETE SET NULL,
  approved_at            TIMESTAMPTZ,
  paid_at                TIMESTAMPTZ,
  notes                  TEXT,
  created_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX partner_commissions_partner_idx ON partner_commissions(partner_id, earned_at DESC);
CREATE INDEX partner_commissions_status_idx ON partner_commissions(status, earned_at);

CREATE SEQUENCE partner_settlement_seq START 1;
