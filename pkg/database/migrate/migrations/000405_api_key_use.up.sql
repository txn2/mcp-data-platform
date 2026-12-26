-- When each key was last used, and what was changed on it, so an administrator
-- can tell which key is safe to delete (#3486).
ALTER TABLE api_keys
    ADD COLUMN IF NOT EXISTS last_used_at    TIMESTAMPTZ,
    -- Uses are recorded from here on. A key older than this that has no last
    -- use may still have been used before.
    ADD COLUMN IF NOT EXISTS use_known_since TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ADD COLUMN IF NOT EXISTS updated_at      TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS updated_by      TEXT NOT NULL DEFAULT '';

-- The same for the keys of the configuration file, which have no row.
CREATE TABLE IF NOT EXISTS file_key_uses (
    name         TEXT        PRIMARY KEY,
    last_used_at TIMESTAMPTZ NOT NULL
);
