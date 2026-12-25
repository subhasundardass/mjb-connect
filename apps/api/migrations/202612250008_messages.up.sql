CREATE TABLE messages (
    id BIGSERIAL PRIMARY KEY,
    organization_id BIGINT NOT NULL REFERENCES organizations(id),
    whatsapp_account_id BIGINT NOT NULL REFERENCES whatsapp_accounts(id) ON DELETE CASCADE,
    group_id BIGINT REFERENCES chat_groups(id) ON DELETE SET NULL,
    contact_id BIGINT REFERENCES contacts(id) ON DELETE SET NULL,
    external_message_id VARCHAR(255) NOT NULL,
    idempotency_key VARCHAR(512) NOT NULL,
    chat_id VARCHAR(255) NOT NULL,
    sender_jid VARCHAR(255),
    sender_name VARCHAR(200),
    direction VARCHAR(10) NOT NULL DEFAULT 'inbound'
        CHECK (direction IN ('inbound', 'outbound')),
    message_type VARCHAR(30) NOT NULL DEFAULT 'unknown',
    body TEXT NOT NULL DEFAULT '',
    sent_at TIMESTAMPTZ NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    raw_payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (whatsapp_account_id, idempotency_key)
);

CREATE UNIQUE INDEX messages_account_external_id_unique
    ON messages (whatsapp_account_id, external_message_id)
    WHERE external_message_id <> '';

CREATE INDEX messages_org_chat_sent_idx
    ON messages (organization_id, chat_id, sent_at DESC, id DESC);

CREATE INDEX messages_org_group_sent_idx
    ON messages (organization_id, group_id, sent_at DESC, id DESC)
    WHERE group_id IS NOT NULL;
