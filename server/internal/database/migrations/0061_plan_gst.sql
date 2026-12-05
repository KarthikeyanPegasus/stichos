-- Plan-level GST for SaaS subscription invoices.

ALTER TABLE plans
  ADD COLUMN tax_rate NUMERIC(5,2) NOT NULL DEFAULT 18
    CHECK (tax_rate >= 0 AND tax_rate <= 100),
  ADD COLUMN hsn_sac VARCHAR(20) NOT NULL DEFAULT '998314';

ALTER TABLE subscription_checkouts
  ADD COLUMN tax_amount NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN total_amount NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN place_of_supply VARCHAR(2),
  ADD COLUMN supply_type VARCHAR(10) NOT NULL DEFAULT 'intra'
    CHECK (supply_type IN ('intra','inter'));

ALTER TABLE subscription_invoices
  ADD COLUMN tax_rate NUMERIC(5,2) NOT NULL DEFAULT 0,
  ADD COLUMN cgst_total NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN sgst_total NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN igst_total NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN cess_total NUMERIC(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN place_of_supply VARCHAR(2),
  ADD COLUMN supply_type VARCHAR(10) NOT NULL DEFAULT 'intra'
    CHECK (supply_type IN ('intra','inter'));

UPDATE subscription_checkouts SET tax_amount=0, total_amount=amount WHERE total_amount=0;
