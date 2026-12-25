DROP INDEX IF EXISTS idx_script_runs_created;
ALTER TABLE script_state
    DROP COLUMN IF EXISTS replaced_at,
    DROP COLUMN IF EXISTS replaced_by,
    DROP COLUMN IF EXISTS replaced_revision,
    DROP COLUMN IF EXISTS replaced;
DROP INDEX IF EXISTS idx_script_versions_saved_by;
ALTER TABLE script_versions DROP COLUMN IF EXISTS saved_by_script;
ALTER TABLE script_schedules DROP COLUMN IF EXISTS ends_on;
