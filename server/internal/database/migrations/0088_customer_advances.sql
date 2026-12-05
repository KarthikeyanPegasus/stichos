-- Explicit customer advances/prepayments on posted receipts.

ALTER TABLE customer_receipts ADD COLUMN is_advance BOOLEAN NOT NULL DEFAULT FALSE;
CREATE INDEX customer_receipts_advance_idx ON customer_receipts(tenant_id, customer_id, receipt_date DESC)
  WHERE is_advance AND status = 'posted';
