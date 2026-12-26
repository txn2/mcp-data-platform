ALTER TABLE table_registrations
    DROP COLUMN IF EXISTS columns_asked,
    DROP COLUMN IF EXISTS changed_at,
    DROP COLUMN IF EXISTS changed_by,
    DROP COLUMN IF EXISTS revision;
