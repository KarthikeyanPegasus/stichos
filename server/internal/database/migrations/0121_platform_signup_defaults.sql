-- Platform-configurable defaults applied when a new workspace is provisioned.
-- A single row controls the default plan and trial length for password and
-- Google signups. Existing tenants keep their current subscription.

CREATE TABLE platform_signup_defaults (
  singleton         BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
  default_plan_code VARCHAR(60) NOT NULL REFERENCES plans(code),
  trial_days        INT NOT NULL DEFAULT 14 CHECK (trial_days BETWEEN 1 AND 365),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO platform_signup_defaults (singleton, default_plan_code, trial_days)
VALUES (TRUE, 'starter', 14)
ON CONFLICT (singleton) DO NOTHING;
