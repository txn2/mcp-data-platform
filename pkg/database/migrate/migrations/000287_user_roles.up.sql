-- Roles an administrator assigned to a person in the platform (#2902). A
-- person presents these on every request beside the roles of their assigned
-- personas, or beside their identity provider roles when no persona is
-- assigned. Keyed by the users directory's record address, normalized, as
-- user_personas is; the row exists before the person first signs in when an
-- administrator added them. The reserved prefix the platform marks an
-- assigned persona with is never a role here.
CREATE TABLE IF NOT EXISTS user_roles (
    email       TEXT        NOT NULL REFERENCES users (email) ON DELETE CASCADE,
    role        TEXT        NOT NULL,
    assigned_by TEXT        NOT NULL,
    assigned_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (email, role),
    CONSTRAINT user_roles_role_shape CHECK (role ~ '^[A-Za-z0-9._:-]{1,128}$'),
    CONSTRAINT user_roles_not_reserved CHECK (role NOT LIKE 'platform-persona:%')
);

-- Every replica reloads the people tables when one changes.
CREATE TRIGGER user_roles_changed AFTER INSERT OR UPDATE OR DELETE ON user_roles
    FOR EACH STATEMENT EXECUTE FUNCTION people_changed_notify();
