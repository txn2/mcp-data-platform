ALTER TABLE audit_logs
    DROP COLUMN IF EXISTS secrets,
    DROP COLUMN IF EXISTS api_key;
