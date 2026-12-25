-- Access given to an API key is bound to the key's id and ends when the key is
-- deleted (#3421). The database ends it, whichever release deletes the key.
ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS id UUID NOT NULL DEFAULT gen_random_uuid();
CREATE UNIQUE INDEX IF NOT EXISTS idx_api_keys_id ON api_keys (id);

-- NULL for a persona, a role, and a key the configuration file defines, which
-- has no row to be bound to: where a stored key and one of the file have the
-- same name, the id says which of the two was given access. 'deleted_key' names a key that is gone and admits
-- nobody: the owner still sees it and can take it out.
ALTER TABLE script_grants ADD COLUMN IF NOT EXISTS key_id UUID REFERENCES api_keys (id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_script_grants_key ON script_grants (key_id) WHERE key_id IS NOT NULL;
ALTER TABLE script_grants DROP CONSTRAINT IF EXISTS script_grants_principal_kind_check;
ALTER TABLE script_grants ADD CONSTRAINT script_grants_principal_kind_check
    CHECK (principal_kind IN ('persona', 'role', 'api_key', 'deleted_key'));

UPDATE script_grants g SET key_id = k.id
  FROM api_keys k
 WHERE g.principal_kind = 'api_key' AND g.principal = k.name AND k.user_email = '' AND g.key_id IS NULL;

-- The ids of the stored keys that callers names, by name; a key that callers
-- names and this does not is one of the configuration file.
ALTER TABLE script_endpoints ADD COLUMN IF NOT EXISTS caller_key_ids JSONB NOT NULL DEFAULT '{}';
CREATE OR REPLACE FUNCTION script_endpoint_binds_keys() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    NEW.caller_key_ids := (SELECT COALESCE(jsonb_object_agg(k.name, k.id), '{}') FROM api_keys k
                            WHERE 'api_key:' || k.name = ANY(NEW.callers));
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_script_endpoints_keys ON script_endpoints;
CREATE TRIGGER trg_script_endpoints_keys BEFORE INSERT OR UPDATE OF callers ON script_endpoints
    FOR EACH ROW EXECUTE FUNCTION script_endpoint_binds_keys();
UPDATE script_endpoints SET callers = callers WHERE array_to_string(callers, ' ') LIKE '%api\_key:%';

-- Ends what was given to the key of one name: runs of automations, and the
-- callers of endpoints.
CREATE OR REPLACE FUNCTION end_api_key_access(key_name TEXT) RETURNS VOID LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM script_grants old USING script_grants ending
     WHERE old.principal_kind = 'deleted_key' AND old.principal = key_name
       AND ending.principal_kind = 'api_key' AND ending.principal = key_name AND ending.script_id = old.script_id;
    UPDATE script_grants SET principal_kind = 'deleted_key', key_id = NULL
     WHERE principal_kind = 'api_key' AND principal = key_name;
    -- updated_at tells each replica that the endpoint it holds has changed.
    UPDATE script_endpoints
       SET callers = array_replace(array_remove(callers, 'deleted_key:' || key_name), 'api_key:' || key_name, 'deleted_key:' || key_name),
           updated_at = clock_timestamp()
     WHERE callers @> ARRAY['api_key:' || key_name];
END;
$$;

-- A key that is made starts with no access, and one that is deleted leaves none.
CREATE OR REPLACE FUNCTION api_key_access_ends() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    PERFORM end_api_key_access(CASE WHEN TG_OP = 'DELETE' THEN OLD.name ELSE NEW.name END);
    RETURN NULL;
END;
$$;
DROP TRIGGER IF EXISTS trg_api_keys_access ON api_keys;
CREATE TRIGGER trg_api_keys_access AFTER INSERT OR DELETE ON api_keys
    FOR EACH ROW EXECUTE FUNCTION api_key_access_ends();

-- A grant is bound as it is written, also by the previous release. A person's
-- own key acts as that person, so access is never given to it.
CREATE OR REPLACE FUNCTION script_grant_binds_key() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    NEW.key_id := (SELECT id FROM api_keys WHERE name = NEW.principal AND user_email = '');
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_script_grants_key ON script_grants;
CREATE TRIGGER trg_script_grants_key BEFORE INSERT ON script_grants
    FOR EACH ROW WHEN (NEW.principal_kind = 'api_key') EXECUTE FUNCTION script_grant_binds_key();

-- When a running replica last had each key of the configuration file, so that
-- one started with another file does not end the access of its keys.
CREATE TABLE IF NOT EXISTS file_api_keys (
    name    TEXT PRIMARY KEY,
    seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
