-- Dedicated permission for organization-wide notification administration.
-- Personal preferences continue to use notifications.edit/view; modifying
-- organization events, recipients, customer settings, templates or delivery
-- history requires settings.notifications (owner and manager by default).

INSERT INTO permissions (code, module, action, description)
VALUES ('settings.notifications', 'settings', 'notifications',
        'Manage organization notification configuration and delivery history')
ON CONFLICT (code) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON p.code = 'settings.notifications'
WHERE r.code IN ('owner', 'manager')
ON CONFLICT DO NOTHING;
