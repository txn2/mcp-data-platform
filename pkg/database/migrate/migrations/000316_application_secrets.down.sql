ALTER TABLE applications DROP COLUMN IF EXISTS secret_connections;
DROP INDEX IF EXISTS idx_gateway_secrets_application;
DELETE FROM gateway_secrets WHERE application <> '';
ALTER TABLE gateway_secrets
    DROP COLUMN IF EXISTS person,
    DROP COLUMN IF EXISTS app_secret,
    DROP COLUMN IF EXISTS application;
