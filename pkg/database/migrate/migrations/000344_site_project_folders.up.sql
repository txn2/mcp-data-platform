-- A site serves a project's Resources folder (#3567), at its own prefixes and
-- behind one environment.
ALTER TABLE site_media DROP CONSTRAINT IF EXISTS site_media_scope_check;
ALTER TABLE site_media ADD CONSTRAINT site_media_scope_check
    CHECK (scope IN ('global', 'persona', 'user', 'project'));
ALTER TABLE site_environment_media DROP CONSTRAINT IF EXISTS site_environment_media_scope_check;
ALTER TABLE site_environment_media ADD CONSTRAINT site_environment_media_scope_check
    CHECK (scope IN ('global', 'persona', 'user', 'project'));
