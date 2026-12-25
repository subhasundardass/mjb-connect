DELETE FROM role_permissions
WHERE permission_id IN (SELECT id FROM permissions WHERE code IN ('groups.access_all','groups.assign'));
DELETE FROM permissions WHERE code IN ('groups.access_all','groups.assign');
DROP TABLE IF EXISTS user_group_access;
