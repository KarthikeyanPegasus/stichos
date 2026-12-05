-- Support SLA policies, due times and resolution tracking.

CREATE TABLE support_sla_policies (
  priority            VARCHAR(20) PRIMARY KEY
                      CHECK (priority IN ('low','normal','high','urgent')),
  first_response_hours INT NOT NULL CHECK (first_response_hours > 0),
  resolution_hours     INT NOT NULL CHECK (resolution_hours > 0),
  enabled              BOOLEAN NOT NULL DEFAULT TRUE,
  updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO support_sla_policies (priority, first_response_hours, resolution_hours) VALUES
  ('urgent', 1, 8), ('high', 4, 24), ('normal', 8, 48), ('low', 24, 72)
ON CONFLICT (priority) DO NOTHING;

ALTER TABLE support_tickets
  ADD COLUMN first_response_due_at TIMESTAMPTZ,
  ADD COLUMN resolution_due_at TIMESTAMPTZ,
  ADD COLUMN first_response_at TIMESTAMPTZ,
  ADD COLUMN resolved_at TIMESTAMPTZ;

UPDATE support_tickets st
SET first_response_due_at = st.created_at + make_interval(hours => p.first_response_hours),
    resolution_due_at = st.created_at + make_interval(hours => p.resolution_hours)
FROM support_sla_policies p
WHERE p.priority = st.priority;
