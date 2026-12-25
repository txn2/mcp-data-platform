DROP TABLE IF EXISTS file_api_keys;
DROP TRIGGER IF EXISTS trg_script_endpoints_keys ON script_endpoints;
DROP FUNCTION IF EXISTS script_endpoint_binds_keys();
ALTER TABLE script_endpoints DROP COLUMN IF EXISTS caller_key_ids;
DROP TRIGGER IF EXISTS trg_script_grants_key ON script_grants;
DROP FUNCTION IF EXISTS script_grant_binds_key();
DROP TRIGGER IF EXISTS trg_api_keys_access ON api_keys;
DROP FUNCTION IF EXISTS api_key_access_ends();
DROP FUNCTION IF EXISTS end_api_key_access(TEXT);
UPDATE script_endpoints SET callers = ARRAY(SELECT c FROM unnest(callers) c WHERE c NOT LIKE 'deleted\_key:%')
 WHERE EXISTS (SELECT 1 FROM unnest(callers) c WHERE c LIKE 'deleted\_key:%');
DELETE FROM script_grants WHERE principal_kind = 'deleted_key';
ALTER TABLE script_grants DROP CONSTRAINT IF EXISTS script_grants_principal_kind_check;
ALTER TABLE script_grants ADD CONSTRAINT script_grants_principal_kind_check
    CHECK (principal_kind IN ('persona', 'role', 'api_key'));
DROP INDEX IF EXISTS idx_script_grants_key;
ALTER TABLE script_grants DROP COLUMN IF EXISTS key_id;
DROP INDEX IF EXISTS idx_api_keys_id;
ALTER TABLE api_keys DROP COLUMN IF EXISTS id;
