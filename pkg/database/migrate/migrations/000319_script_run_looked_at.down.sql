ALTER TABLE script_runs
    DROP COLUMN IF EXISTS looked_note,
    DROP COLUMN IF EXISTS looked_by,
    DROP COLUMN IF EXISTS looked_at;
