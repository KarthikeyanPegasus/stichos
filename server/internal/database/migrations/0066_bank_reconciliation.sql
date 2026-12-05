-- Bank statement import and reconciliation against receipts and expenses.

CREATE TABLE bank_statements (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  account_name  VARCHAR(160) NOT NULL,
  statement_from DATE,
  statement_to   DATE,
  file_name     VARCHAR(255),
  line_count    INT NOT NULL DEFAULT 0,
  created_by    UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX bank_statements_tenant_idx ON bank_statements(tenant_id, created_at DESC);

CREATE TABLE bank_statement_lines (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  statement_id    UUID NOT NULL REFERENCES bank_statements(id) ON DELETE CASCADE,
  txn_date        DATE NOT NULL,
  description     VARCHAR(500) NOT NULL,
  reference       VARCHAR(160),
  debit           NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (debit >= 0),
  credit          NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (credit >= 0),
  balance         NUMERIC(19,4),
  status          VARCHAR(20) NOT NULL DEFAULT 'unmatched'
                  CHECK (status IN ('unmatched','matched','ignored')),
  matched_type    VARCHAR(30) CHECK (matched_type IN ('customer_receipt','expense')),
  matched_id      UUID,
  matched_at      TIMESTAMPTZ,
  matched_by      UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX bank_statement_lines_statement_idx ON bank_statement_lines(tenant_id, statement_id, txn_date);
CREATE INDEX bank_statement_lines_status_idx ON bank_statement_lines(tenant_id, status);
