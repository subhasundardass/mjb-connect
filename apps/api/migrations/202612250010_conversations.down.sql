DROP INDEX IF EXISTS conversations_org_department_idx;
DROP INDEX IF EXISTS conversations_org_assignee_idx;
DROP INDEX IF EXISTS conversations_org_activity_idx;
DROP TABLE IF EXISTS conversations;

DELETE FROM role_permissions
WHERE permission_id IN (
    SELECT id FROM permissions
    WHERE code IN ('conversations.read', 'conversations.manage')
);
DELETE FROM permissions
WHERE code IN ('conversations.read', 'conversations.manage');
