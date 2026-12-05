-- Product media for the catalogue and public storefront.

ALTER TABLE products
  ADD COLUMN image_attachment_id UUID REFERENCES attachments(id) ON DELETE SET NULL;
CREATE INDEX products_image_idx ON products(tenant_id, image_attachment_id);
