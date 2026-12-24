-- The older release cannot name a project's folder, so those mounts go.
DELETE FROM site_environment_media WHERE scope = 'project';
DELETE FROM site_media WHERE scope = 'project';
ALTER TABLE site_environment_media DROP CONSTRAINT IF EXISTS site_environment_media_scope_check;
ALTER TABLE site_environment_media ADD CONSTRAINT site_environment_media_scope_check
    CHECK (scope IN ('global', 'persona', 'user'));
ALTER TABLE site_media DROP CONSTRAINT IF EXISTS site_media_scope_check;
ALTER TABLE site_media ADD CONSTRAINT site_media_scope_check
    CHECK (scope IN ('global', 'persona', 'user'));
