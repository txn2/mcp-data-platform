DROP INDEX IF EXISTS idx_approval_requests_one_pending_app_env;
DELETE FROM approval_requests WHERE subject_kind = 'application_environment' OR purpose IN ('site_application', 'application_identity');
DROP INDEX IF EXISTS idx_approval_requests_one_pending_site_env;
CREATE UNIQUE INDEX IF NOT EXISTS idx_approval_requests_one_pending_site_env
    ON approval_requests (site_id, target) WHERE status = 'pending' AND subject_kind = 'site_environment';
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_version_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_version_check
    CHECK (version > 0 OR subject_kind IN ('site_environment', 'call'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_subject_present;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_subject_present
    CHECK ((subject_kind = 'script_version' AND script_id IS NOT NULL)
        OR (subject_kind = 'site_release' AND site_release_id IS NOT NULL)
        OR (subject_kind = 'site_environment' AND site_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'call' AND call_tool <> '' AND call_connection <> '' AND calls_asked > 0));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_purpose_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_purpose_check
    CHECK (purpose IN ('form_public', 'site_promote', 'site_public', 'site_redirect', 'call_handler', 'call_allowance'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_subject_kind_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_subject_kind_check
    CHECK (subject_kind IN ('script_version', 'site_release', 'site_environment', 'call'));
ALTER TABLE approval_requests DROP COLUMN IF EXISTS application_id;
UPDATE script_endpoints SET auth_mode = 'authenticated' WHERE auth_mode = 'application';
ALTER TABLE script_endpoints DROP CONSTRAINT IF EXISTS script_endpoints_auth_mode_check;
ALTER TABLE script_endpoints ADD CONSTRAINT script_endpoints_auth_mode_check
    CHECK (auth_mode IN ('authenticated', 'public', 'bot_check'));
ALTER TABLE script_endpoints DROP COLUMN IF EXISTS token_audiences;
ALTER TABLE site_environments DROP CONSTRAINT IF EXISTS site_environments_access_check;
ALTER TABLE site_environments DROP COLUMN IF EXISTS access;
DROP TABLE IF EXISTS application_sessions;
DROP TABLE IF EXISTS application_sign_ins;
DROP TABLE IF EXISTS application_identity_providers;
