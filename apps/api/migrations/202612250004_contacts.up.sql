ALTER TABLE contacts
    ADD COLUMN status VARCHAR(20) NOT NULL DEFAULT 'active'
    CHECK (status IN ('active', 'inactive'));

CREATE INDEX contacts_org_status_name_idx
    ON contacts (organization_id, status, LOWER(display_name));
