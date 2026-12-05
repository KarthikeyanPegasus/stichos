-- Support tickets and time-boxed platform-admin impersonation.

-- Session marker for impersonation. A session with impersonated_by set gets
-- wildcard tenant permissions and is rejected once impersonation_expires_at
-- passes (enforced through the normal session expiry check).
ALTER TABLE sessions
  ADD COLUMN impersonated_by UUID REFERENCES users(id) ON DELETE SET NULL,
  ADD COLUMN impersonation_reason TEXT,
  ADD COLUMN impersonation_expires_at TIMESTAMPTZ;

CREATE TABLE support_tickets (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  ticket_number  VARCHAR(40) NOT NULL,
  subject        VARCHAR(200) NOT NULL,
  description    TEXT NOT NULL,
  category       VARCHAR(40) NOT NULL DEFAULT 'general'
                 CHECK (category IN ('general','billing','bug','feature','data','onboarding')),
  priority       VARCHAR(20) NOT NULL DEFAULT 'normal'
                 CHECK (priority IN ('low','normal','high','urgent')),
  status         VARCHAR(20) NOT NULL DEFAULT 'open'
                 CHECK (status IN ('open','pending','resolved','closed')),
  created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  assigned_to    UUID REFERENCES users(id) ON DELETE SET NULL,
  last_reply_at  TIMESTAMPTZ,
  closed_at      TIMESTAMPTZ,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, ticket_number),
  UNIQUE (tenant_id, id)
);
CREATE INDEX support_tickets_tenant_status_idx ON support_tickets(tenant_id, status, created_at DESC);
CREATE INDEX support_tickets_platform_idx ON support_tickets(status, created_at DESC);

CREATE TABLE support_ticket_messages (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  ticket_id      UUID NOT NULL,
  author_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  author_role    VARCHAR(20) NOT NULL CHECK (author_role IN ('requester','support')),
  body           TEXT NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, ticket_id) REFERENCES support_tickets(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX support_ticket_messages_ticket_idx ON support_ticket_messages(ticket_id, created_at);

-- Support permissions and grants to existing owner/manager roles so the
-- feature works for tenants created before this migration.
INSERT INTO permissions (code, module, action, description) VALUES
  ('support.view', 'support', 'view', 'View support tickets'),
  ('support.create', 'support', 'create', 'Open support tickets'),
  ('support.reply', 'support', 'reply', 'Reply to support tickets'),
  ('support.manage', 'support', 'manage', 'Change ticket status and assignment')
ON CONFLICT (code) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
CROSS JOIN permissions p
WHERE r.code IN ('owner','manager') AND p.code LIKE 'support.%'
ON CONFLICT DO NOTHING;
