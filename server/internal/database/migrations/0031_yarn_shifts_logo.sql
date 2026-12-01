-- Yarn/fabric specification on sales orders, tenant shift timings, and
-- machine/shift/unit capture on production entries.

ALTER TABLE sales_orders
  ADD COLUMN gsm NUMERIC(10,2) CHECK (gsm IS NULL OR gsm >= 0),
  ADD COLUMN loop_length TEXT,
  ADD COLUMN texture TEXT,
  ADD COLUMN mill_name VARCHAR(200),
  ADD COLUMN yarn_thickness_counts VARCHAR(60),
  ADD COLUMN yarn_bag_count INT CHECK (yarn_bag_count IS NULL OR yarn_bag_count >= 0),
  ADD COLUMN error_rate NUMERIC(6,2) CHECK (error_rate IS NULL OR (error_rate >= 0 AND error_rate <= 100)),
  ADD COLUMN roll_weight NUMERIC(10,3) CHECK (roll_weight IS NULL OR roll_weight >= 0);

CREATE TABLE tenant_shifts (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name        VARCHAR(80) NOT NULL,
  start_time  TIME NOT NULL,
  end_time    TIME NOT NULL,
  sequence    INT NOT NULL DEFAULT 1,
  status      VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, name),
  UNIQUE (tenant_id, id)
);
CREATE INDEX tenant_shifts_tenant_idx ON tenant_shifts(tenant_id, sequence);
CREATE TRIGGER tenant_shifts_set_updated_at BEFORE UPDATE ON tenant_shifts
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE production_entries
  ADD COLUMN shift_id UUID,
  ADD COLUMN unit VARCHAR(20) NOT NULL DEFAULT 'pcs',
  ADD CONSTRAINT production_entries_shift_fk
    FOREIGN KEY (tenant_id, shift_id) REFERENCES tenant_shifts(tenant_id, id) ON DELETE SET NULL;

CREATE INDEX production_entries_shift_idx ON production_entries(tenant_id, shift_id);
