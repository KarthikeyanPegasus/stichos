-- Faster expiry lookups for shelf-life alerts and FEFO ordering.

CREATE INDEX material_lots_expiry_idx ON material_lots(tenant_id, expiry_date)
  WHERE expiry_date IS NOT NULL;
