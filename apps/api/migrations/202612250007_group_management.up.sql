CREATE INDEX chat_groups_org_status_subject_idx
    ON chat_groups (organization_id, status, LOWER(subject));

CREATE INDEX group_members_group_active_idx
    ON group_members (group_id, is_admin DESC, display_name)
    WHERE left_at IS NULL;
