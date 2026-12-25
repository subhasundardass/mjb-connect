DELETE FROM role_permissions
WHERE permission_id IN (SELECT id FROM permissions WHERE code='groups.categories.manage');
DELETE FROM permissions WHERE code='groups.categories.manage';
ALTER TABLE chat_groups DROP COLUMN IF EXISTS category_id;
DROP TABLE IF EXISTS group_categories;
