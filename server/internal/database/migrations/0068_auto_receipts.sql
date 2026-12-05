-- Link provider payment attempts to the receipt they generated.

ALTER TABLE payment_attempts
  ADD COLUMN receipt_id UUID REFERENCES customer_receipts(id) ON DELETE SET NULL;
CREATE INDEX payment_attempts_receipt_idx ON payment_attempts(tenant_id, receipt_id);
