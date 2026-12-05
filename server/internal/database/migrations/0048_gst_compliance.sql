-- GST tax split, GSTR-1 periods and e-invoice / e-way bill groundwork.

ALTER TABLE sales_invoices
  ADD COLUMN place_of_supply VARCHAR(2),
  ADD COLUMN supply_type VARCHAR(10) NOT NULL DEFAULT 'intra'
    CHECK (supply_type IN ('intra','inter')),
  ADD COLUMN cgst_total NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN sgst_total NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN igst_total NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN cess_total NUMERIC(19,4) NOT NULL DEFAULT 0;

CREATE TABLE tax_periods (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  period_start DATE NOT NULL,
  period_end   DATE NOT NULL,
  status       VARCHAR(20) NOT NULL DEFAULT 'open'
               CHECK (status IN ('open','closed')),
  totals       JSONB NOT NULL DEFAULT '{}'::jsonb,
  closed_by    UUID REFERENCES users(id) ON DELETE SET NULL,
  closed_at    TIMESTAMPTZ,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, period_start, period_end)
);
CREATE INDEX tax_periods_tenant_idx ON tax_periods(tenant_id, period_start DESC);

-- E-invoice / e-way bill submissions. Rows are created only once a provider
-- integration is configured for the tenant; the actual IRN/EWB number is
-- written back by the provider webhook or polling worker.
CREATE TABLE gst_document_submissions (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  invoice_id     UUID NOT NULL,
  document_type  VARCHAR(20) NOT NULL CHECK (document_type IN ('e_invoice','e_way_bill')),
  status         VARCHAR(20) NOT NULL DEFAULT 'queued'
                 CHECK (status IN ('queued','submitted','generated','failed','cancelled')),
  provider       VARCHAR(60) NOT NULL,
  reference      VARCHAR(160),
  irn            VARCHAR(100),
  ewb_number     VARCHAR(40),
  payload        JSONB NOT NULL DEFAULT '{}'::jsonb,
  response       JSONB NOT NULL DEFAULT '{}'::jsonb,
  error_message  TEXT,
  created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, invoice_id) REFERENCES sales_invoices(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX gst_document_submissions_invoice_idx ON gst_document_submissions(tenant_id, invoice_id, document_type);
