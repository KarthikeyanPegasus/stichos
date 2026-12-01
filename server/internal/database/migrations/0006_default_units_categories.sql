-- Default units and categories for existing tenants. New tenants are seeded in
-- the application provisioning transaction with the same values.

INSERT INTO units_of_measure (tenant_id, code, name, dimension, precision)
SELECT t.id, v.code, v.name, v.dimension, v.precision
FROM tenants t
CROSS JOIN (VALUES
  ('PCS', 'Pieces', 'count', 0),
  ('KG', 'Kilograms', 'weight', 3),
  ('MTR', 'Metres', 'length', 2),
  ('LTR', 'Litres', 'volume', 3),
  ('BOX', 'Boxes', 'count', 0),
  ('HRS', 'Hours', 'time', 2)
) AS v(code, name, dimension, precision)
ON CONFLICT (tenant_id, code) DO NOTHING;

INSERT INTO product_categories (tenant_id, code, name)
SELECT t.id, v.code, v.name
FROM tenants t
CROSS JOIN (VALUES
  ('APPAREL', 'Apparel'),
  ('SERVICE', 'Services')
) AS v(code, name)
ON CONFLICT (tenant_id, code) DO NOTHING;

INSERT INTO material_categories (tenant_id, code, name)
SELECT t.id, v.code, v.name
FROM tenants t
CROSS JOIN (VALUES
  ('YARN', 'Yarn'),
  ('FABRIC', 'Fabric'),
  ('PACKAGING', 'Packaging'),
  ('CONSUMABLE', 'Consumables')
) AS v(code, name)
ON CONFLICT (tenant_id, code) DO NOTHING;
