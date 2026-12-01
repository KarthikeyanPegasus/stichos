-- Plan discounts, offers and coupon codes managed by platform admins.

CREATE TABLE plan_coupons (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  plan_id          UUID REFERENCES plans(id) ON DELETE CASCADE,
  code             VARCHAR(60) NOT NULL,
  description      TEXT,
  discount_type    VARCHAR(20) NOT NULL DEFAULT 'percent'
                   CHECK (discount_type IN ('percent','fixed')),
  discount_value   NUMERIC(19,4) NOT NULL CHECK (discount_value >= 0),
  max_redemptions  INT CHECK (max_redemptions IS NULL OR max_redemptions >= 0),
  redeemed_count   INT NOT NULL DEFAULT 0 CHECK (redeemed_count >= 0),
  starts_at        TIMESTAMPTZ,
  ends_at          TIMESTAMPTZ,
  status           VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX plan_coupons_code_uq ON plan_coupons (upper(code));
CREATE INDEX plan_coupons_plan_idx ON plan_coupons(plan_id, status);
CREATE TRIGGER plan_coupons_set_updated_at BEFORE UPDATE ON plan_coupons
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();
