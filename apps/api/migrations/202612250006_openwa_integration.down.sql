DROP INDEX IF EXISTS whatsapp_accounts_openwa_session_unique;

ALTER TABLE whatsapp_accounts
    DROP COLUMN IF EXISTS openwa_webhook_id,
    DROP COLUMN IF EXISTS openwa_session_id;
