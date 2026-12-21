DROP INDEX IF EXISTS idx_script_versions_change;
ALTER TABLE script_versions DROP COLUMN IF EXISTS change_scripts;
ALTER TABLE script_versions DROP COLUMN IF EXISTS change_id;
ALTER TABLE call_records DROP COLUMN IF EXISTS files_sent;
