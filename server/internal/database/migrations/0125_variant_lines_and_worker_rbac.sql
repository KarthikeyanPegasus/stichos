-- Structured variant snapshots on sales orders, invoices and work orders, plus
-- least-privilege cleanup for the built-in worker role.
--
-- Variant attributes are snapshotted alongside the relationship so historical
-- documents keep the size/colour sold even if the catalogue variant changes.

ALTER TABLE sales_order_lines
  ADD COLUMN IF NOT EXISTS product_id UUID REFERENCES products(id) ON DELETE SET NULL,
  ADD COLUMN IF NOT EXISTS variant_id UUID REFERENCES product_variants(id) ON DELETE SET NULL,
  ADD COLUMN IF NOT EXISTS variant_code VARCHAR(60),
  ADD COLUMN IF NOT EXISTS size VARCHAR(40),
  ADD COLUMN IF NOT EXISTS color VARCHAR(60);

ALTER TABLE sales_invoice_lines
  ADD COLUMN IF NOT EXISTS product_id UUID REFERENCES products(id) ON DELETE SET NULL,
  ADD COLUMN IF NOT EXISTS variant_id UUID REFERENCES product_variants(id) ON DELETE SET NULL,
  ADD COLUMN IF NOT EXISTS variant_code VARCHAR(60),
  ADD COLUMN IF NOT EXISTS size VARCHAR(40),
  ADD COLUMN IF NOT EXISTS color VARCHAR(60);

ALTER TABLE work_orders
  ADD COLUMN IF NOT EXISTS variant_id UUID REFERENCES product_variants(id) ON DELETE SET NULL,
  ADD COLUMN IF NOT EXISTS size VARCHAR(40),
  ADD COLUMN IF NOT EXISTS color VARCHAR(60);

CREATE INDEX IF NOT EXISTS sales_order_lines_variant_idx
  ON sales_order_lines(tenant_id, variant_id) WHERE variant_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS sales_invoice_lines_variant_idx
  ON sales_invoice_lines(tenant_id, variant_id) WHERE variant_id IS NOT NULL;

-- Workers report assigned production work through their portal and do not need
-- access to every sales order or its commercial value.
DELETE FROM role_permissions rp
USING roles r, permissions p
WHERE rp.role_id = r.id
  AND rp.permission_id = p.id
  AND r.is_system
  AND r.code = 'worker'
  AND p.code = 'orders.view';
