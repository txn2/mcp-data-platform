DROP TRIGGER IF EXISTS trg_gateway_secrets_value ON gateway_secrets;
DROP FUNCTION IF EXISTS secret_value_dated();
ALTER TABLE gateway_secrets
    DROP COLUMN IF EXISTS use_known_since,
    DROP COLUMN IF EXISTS last_used_at,
    DROP COLUMN IF EXISTS value_ends_on,
    DROP COLUMN IF EXISTS value_set_by,
    DROP COLUMN IF EXISTS value_set_at;
