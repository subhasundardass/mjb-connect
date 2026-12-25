ALTER TABLE users
    DROP COLUMN department_id;

DROP TABLE departments;

DELETE FROM role_permissions
WHERE permission_id IN (
    SELECT id
    FROM permissions
    WHERE code IN (
        'organization.read',
        'organization.manage',
        'departments.read',
        'departments.manage'
    )
);

DELETE FROM permissions
WHERE code IN (
    'organization.read',
    'organization.manage',
    'departments.read',
    'departments.manage'
);