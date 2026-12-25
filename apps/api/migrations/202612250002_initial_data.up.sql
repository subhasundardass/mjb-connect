INSERT INTO organizations (name, slug)
VALUES ('MJB Group', 'mjb-group')
ON CONFLICT (slug) DO NOTHING;

INSERT INTO permissions (code, description) VALUES
    ('users.read', 'View users'),
    ('users.manage', 'Create, update and disable users'),
    ('roles.manage', 'Manage roles and permissions'),
    ('contacts.read', 'View contacts'),
    ('contacts.manage', 'Manage contacts'),
    ('groups.read', 'View WhatsApp groups'),
    ('groups.manage', 'Manage WhatsApp groups'),
    ('messaging.read', 'View messages'),
    ('messaging.send', 'Send messages'),
    ('accounts.read', 'View WhatsApp accounts'),
    ('accounts.manage', 'Manage WhatsApp accounts'),
    ('reports.read', 'View reports'),
    ('audit.read', 'View audit logs')
ON CONFLICT (code) DO NOTHING;

INSERT INTO roles (organization_id, name, description, is_system)
VALUES
    (NULL, 'Super Admin', 'System-wide administrator', TRUE)
ON CONFLICT DO NOTHING;

INSERT INTO roles (organization_id, name, description, is_system)
SELECT o.id, r.name, r.description, TRUE
FROM organizations o
CROSS JOIN (VALUES
    ('Admin', 'Organization administrator'),
    ('Manager', 'Department and group manager'),
    ('Staff', 'Standard staff access')
) AS r(name, description)
WHERE o.slug = 'mjb-group'
ON CONFLICT DO NOTHING;

-- Super Admin gets every permission.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
CROSS JOIN permissions p
WHERE r.organization_id IS NULL
  AND LOWER(r.name) = 'super admin'
ON CONFLICT DO NOTHING;

-- Admin gets every organization permission.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN organizations o ON o.id = r.organization_id
CROSS JOIN permissions p
WHERE o.slug = 'mjb-group'
  AND LOWER(r.name) = 'admin'
ON CONFLICT DO NOTHING;

-- Manager permissions.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN organizations o ON o.id = r.organization_id
JOIN permissions p ON p.code IN (
    'contacts.read', 'contacts.manage',
    'groups.read', 'groups.manage',
    'messaging.read', 'messaging.send',
    'accounts.read', 'reports.read'
)
WHERE o.slug = 'mjb-group'
  AND LOWER(r.name) = 'manager'
ON CONFLICT DO NOTHING;

-- Staff permissions.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN organizations o ON o.id = r.organization_id
JOIN permissions p ON p.code IN (
    'contacts.read',
    'groups.read',
    'messaging.read',
    'reports.read'
)
WHERE o.slug = 'mjb-group'
  AND LOWER(r.name) = 'staff'
ON CONFLICT DO NOTHING;
