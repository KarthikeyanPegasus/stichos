-- Buyer purchase-order references and delivery instructions on sales orders.

ALTER TABLE sales_orders
  ADD COLUMN customer_po_number VARCHAR(80),
  ADD COLUMN delivery_address TEXT,
  ADD COLUMN shipping_terms VARCHAR(160);
CREATE INDEX sales_orders_customer_po_idx
  ON sales_orders(tenant_id, customer_id, lower(customer_po_number))
  WHERE customer_po_number IS NOT NULL;
