-- When a secret's value was entered and until when it is good, apart from
-- other changes to the secret, and when it was last used (#3488, #3489).
ALTER TABLE gateway_secrets
    -- NULL on a value from before this release: only updated_at is known, and
    -- it moves with every change.
    ADD COLUMN IF NOT EXISTS value_set_at    TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS value_set_by    TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS value_ends_on   DATE,
    ADD COLUMN IF NOT EXISTS last_used_at    TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS use_known_since TIMESTAMPTZ NOT NULL DEFAULT NOW();

-- In the database, so that a value the previous release writes during an
-- upgrade is dated too. A value that is only sealed again keeps updated_at,
-- and keeps its date.
CREATE OR REPLACE FUNCTION secret_value_dated() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.value <> '' AND (TG_OP = 'INSERT'
        OR (NEW.value IS DISTINCT FROM OLD.value AND NEW.updated_at IS DISTINCT FROM OLD.updated_at)) THEN
        NEW.value_set_at := NOW();
        NEW.value_set_by := COALESCE(NULLIF(NEW.updated_by, ''), NEW.created_by, '');
    END IF;
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_gateway_secrets_value ON gateway_secrets;
CREATE TRIGGER trg_gateway_secrets_value BEFORE INSERT OR UPDATE ON gateway_secrets
    FOR EACH ROW EXECUTE FUNCTION secret_value_dated();
