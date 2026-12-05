-- Dunning rules and reminder log for overdue customer invoices.

CREATE TABLE dunning_rules (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name             VARCHAR(120) NOT NULL,
  days_offset      INT NOT NULL,
  enabled          BOOLEAN NOT NULL DEFAULT TRUE,
  template_subject VARCHAR(200) NOT NULL DEFAULT '',
  template_body    TEXT NOT NULL DEFAULT '',
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, name)
);

CREATE TABLE dunning_log (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  invoice_id    UUID NOT NULL REFERENCES sales_invoices(id) ON DELETE CASCADE,
  rule_id       UUID NOT NULL REFERENCES dunning_rules(id) ON DELETE CASCADE,
  rule_name     VARCHAR(120) NOT NULL,
  channel       VARCHAR(20) NOT NULL CHECK (channel IN ('email','in_app')),
  status        VARCHAR(20) NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','sent','skipped','failed')),
  recipient     VARCHAR(240),
  error_message TEXT,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, invoice_id, rule_id)
);
CREATE INDEX dunning_log_invoice_idx ON dunning_log(tenant_id, invoice_id, created_at DESC);
