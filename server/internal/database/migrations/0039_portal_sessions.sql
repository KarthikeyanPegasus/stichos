-- Central order portal: one buyer sign-in across the suppliers they use.

CREATE TABLE portal_sessions (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email        CITEXT NOT NULL,
  account_ids  JSONB NOT NULL DEFAULT '[]'::jsonb,
  token_hash   TEXT NOT NULL UNIQUE,
  expires_at   TIMESTAMPTZ NOT NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  revoked_at   TIMESTAMPTZ
);
CREATE INDEX portal_sessions_active_idx ON portal_sessions(expires_at) WHERE revoked_at IS NULL;
