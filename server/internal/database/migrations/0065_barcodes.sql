-- Optional barcode/QR value on materials and products for scanning and labels.

ALTER TABLE materials ADD COLUMN barcode VARCHAR(120);
ALTER TABLE products ADD COLUMN barcode VARCHAR(120);

CREATE UNIQUE INDEX materials_barcode_idx ON materials(tenant_id, barcode) WHERE barcode IS NOT NULL;
CREATE UNIQUE INDEX products_barcode_idx ON products(tenant_id, barcode) WHERE barcode IS NOT NULL;
