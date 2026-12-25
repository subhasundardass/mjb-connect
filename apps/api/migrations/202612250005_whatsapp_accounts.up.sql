CREATE INDEX whatsapp_accounts_org_created_idx
    ON whatsapp_accounts (organization_id, created_at DESC);
