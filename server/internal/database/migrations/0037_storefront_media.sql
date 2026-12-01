-- Storefront media: custom logo, cover image and a small image gallery.

ALTER TABLE tenant_storefronts
  ADD COLUMN logo_attachment_id UUID REFERENCES attachments(id) ON DELETE SET NULL,
  ADD COLUMN hero_attachment_id UUID REFERENCES attachments(id) ON DELETE SET NULL,
  ADD COLUMN gallery JSONB NOT NULL DEFAULT '[]'::jsonb;
