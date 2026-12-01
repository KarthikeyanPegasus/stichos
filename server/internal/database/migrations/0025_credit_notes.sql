-- Credit and debit notes with invoice linkage.

ALTER TABLE sales_invoices
  ADD COLUMN credit_total NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (credit_total >= 0),
  ADD COLUMN debit_total NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (debit_total >= 0);

CREATE TABLE credit_notes (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  note_number    VARCHAR(40) NOT NULL,
  note_type      VARCHAR(10) NOT NULL CHECK (note_type IN ('credit','debit')),
  customer_id    UUID NOT NULL,
  invoice_id     UUID,
  note_date      DATE NOT NULL,
  status         VARCHAR(20) NOT NULL DEFAULT 'draft'
                 CHECK (status IN ('draft','issued','void')),
  reason         VARCHAR(500),
  currency       CHAR(3) NOT NULL DEFAULT 'INR',
  customer_name  VARCHAR(200) NOT NULL,
  customer_gstin VARCHAR(15),
  subtotal       NUMERIC(19,4) NOT NULL DEFAULT 0,
  tax_total      NUMERIC(19,4) NOT NULL DEFAULT 0,
  round_off      NUMERIC(19,4) NOT NULL DEFAULT 0,
  grand_total    NUMERIC(19,4) NOT NULL DEFAULT 0,
  issued_at      TIMESTAMPTZ,
  voided_at      TIMESTAMPTZ,
  created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  version        INT NOT NULL DEFAULT 1,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, note_number),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id),
  FOREIGN KEY (tenant_id, invoice_id) REFERENCES sales_invoices(tenant_id, id)
);
CREATE INDEX credit_notes_tenant_date_idx ON credit_notes(tenant_id, note_date DESC);
CREATE INDEX credit_notes_tenant_invoice_idx ON credit_notes(tenant_id, invoice_id);
CREATE TRIGGER credit_notes_set_updated_at BEFORE UPDATE ON credit_notes
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE credit_note_lines (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  credit_note_id  UUID NOT NULL,
  description     VARCHAR(500) NOT NULL,
  hsn_code        VARCHAR(20),
  quantity        NUMERIC(20,6) NOT NULL CHECK (quantity > 0),
  unit            VARCHAR(20) NOT NULL DEFAULT 'pcs',
  unit_rate       NUMERIC(19,4) NOT NULL CHECK (unit_rate >= 0),
  tax_rate        NUMERIC(9,4) NOT NULL DEFAULT 0 CHECK (tax_rate >= 0 AND tax_rate <= 100),
  taxable_amount  NUMERIC(19,4) NOT NULL DEFAULT 0,
  tax_amount      NUMERIC(19,4) NOT NULL DEFAULT 0,
  line_total      NUMERIC(19,4) NOT NULL DEFAULT 0,
  sort_order      INT NOT NULL DEFAULT 0,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, credit_note_id) REFERENCES credit_notes(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX credit_note_lines_note_idx ON credit_note_lines(tenant_id, credit_note_id);
