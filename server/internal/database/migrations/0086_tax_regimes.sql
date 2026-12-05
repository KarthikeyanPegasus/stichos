-- Multi-country tax regime snapshots on invoices and credit notes.

ALTER TABLE sales_invoices ADD COLUMN tax_regime VARCHAR(30) NOT NULL DEFAULT 'india_gst';
ALTER TABLE credit_notes ADD COLUMN tax_regime VARCHAR(30) NOT NULL DEFAULT 'india_gst';
