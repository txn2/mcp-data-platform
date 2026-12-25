DROP TABLE IF EXISTS file_key_uses;
ALTER TABLE api_keys
    DROP COLUMN IF EXISTS updated_by,
    DROP COLUMN IF EXISTS updated_at,
    DROP COLUMN IF EXISTS use_known_since,
    DROP COLUMN IF EXISTS last_used_at;
