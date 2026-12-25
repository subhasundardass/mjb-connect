ALTER TABLE whatsapp_accounts
    ADD COLUMN openwa_session_id VARCHAR(100),
    ADD COLUMN openwa_webhook_id VARCHAR(100);

CREATE UNIQUE INDEX whatsapp_accounts_openwa_session_unique
    ON whatsapp_accounts (openwa_session_id)
    WHERE openwa_session_id IS NOT NULL;
