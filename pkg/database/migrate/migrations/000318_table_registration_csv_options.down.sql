ALTER TABLE table_registrations
    DROP COLUMN IF EXISTS conversion_token,
    DROP COLUMN IF EXISTS conversion_at,
    DROP COLUMN IF EXISTS conversion_error,
    DROP COLUMN IF EXISTS conversion_total_bytes,
    DROP COLUMN IF EXISTS conversion_read_bytes,
    DROP COLUMN IF EXISTS conversion_state,
    DROP COLUMN IF EXISTS row_count,
    DROP COLUMN IF EXISTS converted_key,
    DROP COLUMN IF EXISTS columns_given,
    DROP COLUMN IF EXISTS headerless;
