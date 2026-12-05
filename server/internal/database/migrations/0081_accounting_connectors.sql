-- Accounting connector account mappings and push history.

CREATE TABLE accounting_account_mappings (
  tenant_id           UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  provider            VARCHAR(40) NOT NULL,
  local_account       VARCHAR(160) NOT NULL,
  external_account_id VARCHAR(160) NOT NULL,
  external_name       VARCHAR(240) NOT NULL DEFAULT '',
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, provider, local_account)
);

CREATE TABLE accounting_connector_runs (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  provider    VARCHAR(40) NOT NULL,
  period_from DATE NOT NULL,
  period_to   DATE NOT NULL,
  status      VARCHAR(20) NOT NULL DEFAULT 'running'
              CHECK (status IN ('running','completed','failed')),
  pushed      INT NOT NULL DEFAULT 0,
  failed      INT NOT NULL DEFAULT 0,
  error_message TEXT,
  created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at TIMESTAMPTZ
);
CREATE INDEX accounting_connector_runs_tenant_idx
  ON accounting_connector_runs(tenant_id, created_at DESC);

CREATE TABLE accounting_pushed_vouchers (
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  provider    VARCHAR(40) NOT NULL,
  voucher_key VARCHAR(240) NOT NULL,
  run_id      UUID REFERENCES accounting_connector_runs(id) ON DELETE SET NULL,
  pushed_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, provider, voucher_key)
);
