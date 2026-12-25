ALTER TABLE messages
    ADD COLUMN status VARCHAR(20) NOT NULL DEFAULT 'received'
        CHECK (status IN ('pending', 'sent', 'delivered', 'read', 'failed', 'received')),
    ADD COLUMN client_request_id VARCHAR(255),
    ADD COLUMN error_message TEXT,
    ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

CREATE UNIQUE INDEX messages_account_client_request_unique
    ON messages (whatsapp_account_id, client_request_id)
    WHERE client_request_id IS NOT NULL;

CREATE INDEX messages_account_status_idx
    ON messages (whatsapp_account_id, status, created_at DESC);
