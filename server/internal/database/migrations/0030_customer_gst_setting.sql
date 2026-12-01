-- Per-customer GST preference. When false, billing documents (invoices and
-- credit/debit notes) for the customer are created without GST.

ALTER TABLE customers
  ADD COLUMN gst_applicable BOOLEAN NOT NULL DEFAULT true;
