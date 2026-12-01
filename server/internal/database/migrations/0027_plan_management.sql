-- Plan entitlement enforcement policy for platform administrators.

ALTER TABLE plan_entitlements
  ADD COLUMN enforcement VARCHAR(10) NOT NULL DEFAULT 'block'
  CHECK (enforcement IN ('block','warn','overage'));
