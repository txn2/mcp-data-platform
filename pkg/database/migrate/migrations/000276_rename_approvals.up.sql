-- 000276: an agent's rename of an application or a script waits on a person
-- (#2875). An application whose environments include one that requires
-- approval, and a script that is a part of a released application, move the
-- address people use or what an application's release names when renamed, so
-- an agent's rename is carried out on a person's decision: a request about the
-- application (application_rename) or the script (script_rename), whose target
-- is the name asked for and whose source_sha256 names the rename exactly (from
-- which name to which).
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_subject_kind_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_subject_kind_check
    CHECK (subject_kind IN ('script_version', 'site_release', 'site_environment', 'call', 'application_environment',
                            'application', 'script'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_purpose_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_purpose_check
    CHECK (purpose IN ('form_public', 'site_promote', 'site_public', 'site_redirect', 'call_handler', 'call_allowance',
                       'site_application', 'application_identity', 'application_rename', 'script_rename'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_subject_present;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_subject_present
    CHECK ((subject_kind = 'script_version' AND script_id IS NOT NULL)
        OR (subject_kind = 'site_release' AND site_release_id IS NOT NULL)
        OR (subject_kind = 'site_environment' AND site_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'call' AND call_tool <> '' AND call_connection <> '' AND calls_asked > 0)
        OR (subject_kind = 'application_environment' AND application_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'application' AND application_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'script' AND script_id IS NOT NULL AND target <> ''));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_version_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_version_check
    CHECK (version > 0 OR subject_kind IN ('site_environment', 'call', 'application_environment', 'application', 'script'));
-- One rename waits per application; a script's is held to one by
-- idx_approval_requests_one_pending (script_id, purpose, version).
CREATE UNIQUE INDEX IF NOT EXISTS idx_approval_requests_one_pending_app
    ON approval_requests (application_id, purpose) WHERE status = 'pending' AND subject_kind = 'application';
