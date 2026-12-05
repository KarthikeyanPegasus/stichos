-- AQL sampling plans and inspection measurements.

CREATE TABLE aql_plans (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  code            VARCHAR(40) NOT NULL,
  inspection_level VARCHAR(10) NOT NULL DEFAULT 'II',
  aql             NUMERIC(9,4) NOT NULL DEFAULT 2.5,
  lot_min         INT NOT NULL,
  lot_max         INT NOT NULL,
  sample_size     INT NOT NULL,
  accept_number   INT NOT NULL,
  reject_number   INT NOT NULL,
  UNIQUE (code, inspection_level, aql, lot_min)
);

INSERT INTO aql_plans (code, inspection_level, aql, lot_min, lot_max, sample_size, accept_number, reject_number) VALUES
  ('ISO2859-1', 'II', 2.5, 2, 8, 2, 0, 1),
  ('ISO2859-1', 'II', 2.5, 9, 15, 3, 0, 1),
  ('ISO2859-1', 'II', 2.5, 16, 25, 5, 0, 1),
  ('ISO2859-1', 'II', 2.5, 26, 50, 8, 0, 1),
  ('ISO2859-1', 'II', 2.5, 51, 90, 13, 1, 2),
  ('ISO2859-1', 'II', 2.5, 91, 150, 20, 1, 2),
  ('ISO2859-1', 'II', 2.5, 151, 280, 32, 2, 3),
  ('ISO2859-1', 'II', 2.5, 281, 500, 50, 3, 4),
  ('ISO2859-1', 'II', 2.5, 501, 1200, 80, 5, 6),
  ('ISO2859-1', 'II', 2.5, 1201, 3200, 125, 7, 8),
  ('ISO2859-1', 'II', 2.5, 3201, 10000, 200, 10, 11),
  ('ISO2859-1', 'II', 2.5, 10001, 35000, 315, 14, 15)
ON CONFLICT DO NOTHING;

ALTER TABLE qc_inspections
  ADD COLUMN aql_plan_id UUID REFERENCES aql_plans(id) ON DELETE SET NULL,
  ADD COLUMN lot_size NUMERIC(20,6),
  ADD COLUMN sample_size INT,
  ADD COLUMN accept_number INT,
  ADD COLUMN reject_number INT;

CREATE TABLE qc_inspection_measurements (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  inspection_id  UUID NOT NULL REFERENCES qc_inspections(id) ON DELETE CASCADE,
  characteristic VARCHAR(160) NOT NULL,
  unit           VARCHAR(30),
  sample_number  INT NOT NULL,
  measured_value NUMERIC(20,6) NOT NULL,
  lower_limit    NUMERIC(20,6),
  upper_limit    NUMERIC(20,6),
  passed         BOOLEAN NOT NULL DEFAULT TRUE,
  notes          TEXT,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX qc_inspection_measurements_idx ON qc_inspection_measurements(tenant_id, inspection_id, characteristic, sample_number);
