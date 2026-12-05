-- Storefront language and currency options.

ALTER TABLE tenant_storefronts
  ADD COLUMN default_language VARCHAR(5) NOT NULL DEFAULT 'en',
  ADD COLUMN supported_languages JSONB NOT NULL DEFAULT '["en"]'::jsonb,
  ADD COLUMN supported_currencies JSONB NOT NULL DEFAULT '[]'::jsonb;
