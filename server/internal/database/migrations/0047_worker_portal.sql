-- Worker PIN login, sessions and stage assignment.

ALTER TABLE workers ADD COLUMN pin_hash TEXT;

ALTER TABLE work_order_stages
  ADD COLUMN assigned_worker_id UUID REFERENCES workers(id) ON DELETE SET NULL;
CREATE INDEX work_order_stages_worker_idx ON work_order_stages(tenant_id, assigned_worker_id);

CREATE TABLE worker_sessions (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  worker_id  UUID NOT NULL REFERENCES workers(id) ON DELETE CASCADE,
  token_hash TEXT NOT NULL UNIQUE,
  expires_at TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  revoked_at TIMESTAMPTZ
);
CREATE INDEX worker_sessions_active_idx ON worker_sessions(expires_at) WHERE revoked_at IS NULL;
