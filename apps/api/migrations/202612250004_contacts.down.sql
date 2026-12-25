DROP INDEX IF EXISTS contacts_org_status_name_idx;

ALTER TABLE contacts
    DROP COLUMN status;
