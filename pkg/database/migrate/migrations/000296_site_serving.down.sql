DELETE FROM approval_requests WHERE purpose = 'site_folder';
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_purpose_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_purpose_check
    CHECK (purpose IN ('form_public', 'site_promote', 'site_public', 'site_redirect', 'call_handler', 'call_allowance',
                       'site_application', 'application_identity', 'application_rename', 'script_rename'));
ALTER TABLE site_environments DROP COLUMN IF EXISTS render_id, DROP COLUMN IF EXISTS content_stamp,
    DROP COLUMN IF EXISTS content_failures, DROP COLUMN IF EXISTS content_rendered_at;
DROP TABLE IF EXISTS site_renders;
ALTER TABLE site_media DROP COLUMN IF EXISTS content;
DROP VIEW IF EXISTS site_mounted_folders;
DROP TABLE IF EXISTS site_environment_media;
ALTER TABLE site_environments DROP COLUMN IF EXISTS folders_changed_at, DROP COLUMN IF EXISTS shared_cache_seconds;
ALTER TABLE site_traffic_replicas DROP COLUMN IF EXISTS cached, DROP COLUMN IF EXISTS refused;
ALTER TABLE site_traffic DROP COLUMN IF EXISTS cached, DROP COLUMN IF EXISTS refused;
