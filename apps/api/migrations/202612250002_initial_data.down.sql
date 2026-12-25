DELETE FROM role_permissions
WHERE role_id IN (
    SELECT id FROM roles
    WHERE name IN ('Super Admin', 'Admin', 'Manager', 'Staff')
);

DELETE FROM roles
WHERE name IN ('Super Admin', 'Admin', 'Manager', 'Staff');

DELETE FROM permissions
WHERE code IN (
    'users.read', 'users.manage', 'roles.manage',
    'contacts.read', 'contacts.manage',
    'groups.read', 'groups.manage',
    'messaging.read', 'messaging.send',
    'accounts.read', 'accounts.manage',
    'reports.read', 'audit.read'
);

DELETE FROM organizations
WHERE slug = 'mjb-group';
