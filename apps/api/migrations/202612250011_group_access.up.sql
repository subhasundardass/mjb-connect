-- Restrict group visibility to explicitly assigned users. Administrators with
-- groups.access_all retain organization-wide visibility.
CREATE TABLE user_group_access (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    assigned_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, group_id)
);

CREATE INDEX user_group_access_group_idx ON user_group_access(group_id, user_id);

INSERT INTO permissions (code, description) VALUES
    ('groups.access_all', 'View all WhatsApp groups without individual assignment'),
    ('groups.assign', 'Assign WhatsApp groups to organization users')
ON CONFLICT (code) DO NOTHING;

-- Only organization Admin and Super Admin receive unrestricted group visibility.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON p.code = 'groups.access_all'
WHERE (r.organization_id IS NULL AND LOWER(r.name) = 'super admin')
   OR (r.organization_id IS NOT NULL AND LOWER(r.name) = 'admin')
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON p.code = 'groups.assign'
WHERE (r.organization_id IS NULL AND LOWER(r.name) = 'super admin')
   OR (r.organization_id IS NOT NULL AND LOWER(r.name) = 'admin')
ON CONFLICT DO NOTHING;
