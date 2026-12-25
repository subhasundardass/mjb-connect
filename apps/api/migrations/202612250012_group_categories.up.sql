CREATE TABLE group_categories (
    id BIGSERIAL PRIMARY KEY,
    organization_id BIGINT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name VARCHAR(60) NOT NULL,
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, name)
);

CREATE UNIQUE INDEX group_categories_org_name_ci_idx
    ON group_categories (organization_id, LOWER(name));

ALTER TABLE chat_groups
    ADD COLUMN category_id BIGINT REFERENCES group_categories(id) ON DELETE SET NULL;

CREATE INDEX chat_groups_category_idx ON chat_groups(category_id);

INSERT INTO permissions (code, description)
VALUES ('groups.categories.manage', 'Create and manage WhatsApp group categories')
ON CONFLICT (code) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON p.code = 'groups.categories.manage'
WHERE (r.organization_id IS NULL AND LOWER(r.name) = 'super admin')
   OR (r.organization_id IS NOT NULL AND LOWER(r.name) = 'admin')
ON CONFLICT DO NOTHING;
