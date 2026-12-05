-- Allow accounting connectors in tenant_integrations.

ALTER TABLE tenant_integrations DROP CONSTRAINT IF EXISTS tenant_integrations_category_check;
ALTER TABLE tenant_integrations ADD CONSTRAINT tenant_integrations_category_check
  CHECK (category IN ('payment','calendar','notification','accounting'));
