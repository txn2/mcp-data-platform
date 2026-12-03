-- People, their personas and their addresses (#2269, #2882, #2883).

-- Personas an administrator assigned to a person (#2269). A person with at
-- least one row is managed: these are their personas and their identity
-- provider roles are ignored. Keyed by the users directory's record address,
-- normalized; the row exists before the person first signs in when an
-- administrator added them.
CREATE TABLE IF NOT EXISTS user_personas (
    email       TEXT        NOT NULL REFERENCES users (email) ON DELETE CASCADE,
    persona     TEXT        NOT NULL,
    assigned_by TEXT        NOT NULL,
    assigned_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (email, persona)
);

-- Addresses that sign in as a person (#2883). An alias is an address the
-- platform had never seen when it was added; a verified sign-in through it
-- authenticates as the person whose record address is email.
CREATE TABLE IF NOT EXISTS user_aliases (
    alias    TEXT        PRIMARY KEY,
    email    TEXT        NOT NULL REFERENCES users (email) ON DELETE CASCADE,
    added_by TEXT        NOT NULL,
    added_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (alias <> email)
);
CREATE INDEX IF NOT EXISTS idx_user_aliases_email ON user_aliases (email);

-- primary_email is the address the platform shows and emails when an
-- administrator made another of the person's addresses primary (#2883); the
-- record address in email stays what every record is keyed by. no_access
-- refuses every request from the person (#2269).
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS primary_email TEXT,
    ADD COLUMN IF NOT EXISTS no_access     BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS no_access_by  TEXT,
    ADD COLUMN IF NOT EXISTS no_access_at  TIMESTAMPTZ;

-- The address a person chose for their notifications (#2883): their primary
-- or one of their aliases. NULL is the primary.
ALTER TABLE user_notification_prefs
    ADD COLUMN IF NOT EXISTS notify_email TEXT;

-- Every persona the caller held, the one that allowed the call, and the
-- address and subject that actually signed in when it was an alias.
ALTER TABLE audit_logs
    ADD COLUMN IF NOT EXISTS personas          TEXT[],
    ADD COLUMN IF NOT EXISTS allowed_by        TEXT,
    ADD COLUMN IF NOT EXISTS signed_in_email   TEXT,
    ADD COLUMN IF NOT EXISTS signed_in_subject TEXT;

-- Every replica keeps aliases, assignments and No access in memory and
-- reloads them when any of the three changes, whichever replica wrote it.
CREATE OR REPLACE FUNCTION people_changed_notify() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('people_changed', '');
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER user_personas_changed AFTER INSERT OR UPDATE OR DELETE ON user_personas
    FOR EACH STATEMENT EXECUTE FUNCTION people_changed_notify();
CREATE TRIGGER user_aliases_changed AFTER INSERT OR UPDATE OR DELETE ON user_aliases
    FOR EACH STATEMENT EXECUTE FUNCTION people_changed_notify();
CREATE TRIGGER users_people_changed AFTER UPDATE OF no_access, primary_email OR DELETE ON users
    FOR EACH STATEMENT EXECUTE FUNCTION people_changed_notify();
-- personas.combine as Admin > Settings > Personas saves it is read with the
-- people tables, so a saved change reaches every replica the same way.
CREATE TRIGGER platform_settings_personas_changed AFTER INSERT OR UPDATE ON platform_settings
    FOR EACH ROW WHEN (NEW.section = 'personas') EXECUTE FUNCTION people_changed_notify();
