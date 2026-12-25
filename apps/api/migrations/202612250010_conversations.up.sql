CREATE TABLE conversations (
    id BIGSERIAL PRIMARY KEY,
    organization_id BIGINT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    whatsapp_account_id BIGINT NOT NULL REFERENCES whatsapp_accounts(id) ON DELETE CASCADE,
    chat_id VARCHAR(255) NOT NULL,
    group_id BIGINT REFERENCES chat_groups(id) ON DELETE SET NULL,
    contact_id BIGINT REFERENCES contacts(id) ON DELETE SET NULL,
    assigned_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    department_id BIGINT REFERENCES departments(id) ON DELETE SET NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'open'
        CHECK (status IN ('open', 'archived')),
    unread_count INTEGER NOT NULL DEFAULT 0 CHECK (unread_count >= 0),
    last_message_id BIGINT REFERENCES messages(id) ON DELETE SET NULL,
    last_message_at TIMESTAMPTZ,
    last_read_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (whatsapp_account_id, chat_id)
);


-- Backfill conversations from messages already received before this migration.
WITH latest AS (
    SELECT DISTINCT ON (whatsapp_account_id, chat_id)
        id, organization_id, whatsapp_account_id, chat_id, group_id, contact_id, sent_at
    FROM messages
    ORDER BY whatsapp_account_id, chat_id, sent_at DESC, id DESC
), unread AS (
    SELECT organization_id, whatsapp_account_id, chat_id,
           COUNT(*) FILTER (WHERE direction='inbound')::integer AS unread_count
    FROM messages
    GROUP BY organization_id, whatsapp_account_id, chat_id
)
INSERT INTO conversations (
    organization_id, whatsapp_account_id, chat_id, group_id, contact_id,
    last_message_id, last_message_at, unread_count
)
SELECT l.organization_id, l.whatsapp_account_id, l.chat_id, l.group_id, l.contact_id,
       l.id, l.sent_at, u.unread_count
FROM latest l
JOIN unread u USING (organization_id, whatsapp_account_id, chat_id)
ON CONFLICT (whatsapp_account_id, chat_id) DO NOTHING;

CREATE INDEX conversations_org_activity_idx
    ON conversations (organization_id, status, last_message_at DESC NULLS LAST, id DESC);
CREATE INDEX conversations_org_assignee_idx
    ON conversations (organization_id, assigned_user_id, status);
CREATE INDEX conversations_org_department_idx
    ON conversations (organization_id, department_id, status);

INSERT INTO permissions (code, description) VALUES
    ('conversations.read', 'View conversations'),
    ('conversations.manage', 'Assign, archive and manage conversations')
ON CONFLICT (code) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE p.code IN ('conversations.read', 'conversations.manage')
  AND (r.name = 'Super Admin' AND r.organization_id IS NULL
       OR r.name = 'Admin' AND r.organization_id IS NOT NULL)
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE p.code = 'conversations.read'
  AND r.name = 'Manager' AND r.organization_id IS NOT NULL
ON CONFLICT DO NOTHING;
