-- 000297: OAuth clients an administrator registers in the portal (#2958).
--
-- managed marks one: its redirect URIs are matched exactly, and its name,
-- redirect URIs and secret are changed there. Any client the configuration
-- does not name can be revoked, which is kept with who did it and when.
ALTER TABLE oauth_clients
    ADD COLUMN IF NOT EXISTS managed       BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS registered_by TEXT    NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS revoked_by    TEXT    NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS revoked_at    TIMESTAMPTZ;
