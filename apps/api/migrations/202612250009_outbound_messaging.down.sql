DROP INDEX IF EXISTS messages_account_status_idx;
DROP INDEX IF EXISTS messages_account_client_request_unique;

ALTER TABLE messages
    DROP COLUMN IF EXISTS updated_at,
    DROP COLUMN IF EXISTS error_message,
    DROP COLUMN IF EXISTS client_request_id,
    DROP COLUMN IF EXISTS status;
