-- The release before has no logs: their entries, their fields and the logs
-- themselves are lost.
ALTER TABLE project_events DROP COLUMN IF EXISTS value_after;
ALTER TABLE project_events DROP COLUMN IF EXISTS value_before;
DELETE FROM project_events WHERE action IN ('log_entry_added', 'log_entry_changed', 'log_entry_removed', 'log_on', 'log_off');
DROP TRIGGER IF EXISTS trg_portal_knowledge_pages_log_entries ON portal_knowledge_pages;
DROP TRIGGER IF EXISTS trg_projects_log_entries ON projects;
DROP TABLE IF EXISTS project_log_entry_versions;
DROP TABLE IF EXISTS project_log_entries;
DROP FUNCTION IF EXISTS project_log_entries_follow();
DELETE FROM item_attribute_values WHERE item_kind = 'log_entry';
DROP TABLE IF EXISTS project_logs;
DELETE FROM attribute_groups WHERE is_log;
DELETE FROM project_attribute_groups WHERE item_kind = 'log_entry';
ALTER TABLE project_attribute_groups DROP CONSTRAINT IF EXISTS project_attribute_groups_item_kind_check;
ALTER TABLE project_attribute_groups ADD CONSTRAINT project_attribute_groups_item_kind_check
    CHECK (item_kind IN ('epic', 'work_item'));
ALTER TABLE attribute_groups DROP COLUMN IF EXISTS is_log;
