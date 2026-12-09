ALTER TABLE oauth_clients
    DROP COLUMN IF EXISTS revoked_at,
    DROP COLUMN IF EXISTS revoked_by,
    DROP COLUMN IF EXISTS registered_by,
    DROP COLUMN IF EXISTS managed;
