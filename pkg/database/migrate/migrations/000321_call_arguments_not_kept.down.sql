DROP TABLE IF EXISTS connection_call_argument_changes;
ALTER TABLE script_recordings DROP COLUMN IF EXISTS arguments_not_kept_on;
ALTER TABLE call_records DROP COLUMN IF EXISTS arguments_not_kept;
ALTER TABLE audit_logs DROP COLUMN IF EXISTS arguments_not_kept;
