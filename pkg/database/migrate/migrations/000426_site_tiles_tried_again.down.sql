ALTER TABLE site_tiles
    DROP COLUMN IF EXISTS asked_at,
    DROP COLUMN IF EXISTS tries,
    DROP COLUMN IF EXISTS retry_at;
