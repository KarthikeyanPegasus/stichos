-- Rework reason codes and cost capture.

CREATE TABLE rework_reason_codes (
  code       VARCHAR(40) PRIMARY KEY,
  name       VARCHAR(120) NOT NULL,
  category   VARCHAR(40) NOT NULL DEFAULT 'process',
  active     BOOLEAN NOT NULL DEFAULT TRUE
);
INSERT INTO rework_reason_codes (code, name, category) VALUES
  ('MACHINE', 'Machine fault', 'machine'),
  ('MATERIAL', 'Material defect', 'material'),
  ('OPERATOR', 'Operator error', 'people'),
  ('PROCESS', 'Process variation', 'process'),
  ('DESIGN', 'Design/specification', 'design'),
  ('OTHER', 'Other', 'other')
ON CONFLICT (code) DO NOTHING;

ALTER TABLE rework_orders
  ADD COLUMN reason_code_id VARCHAR(40) REFERENCES rework_reason_codes(code) ON DELETE SET NULL,
  ADD COLUMN cost_per_unit NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (cost_per_unit >= 0);
