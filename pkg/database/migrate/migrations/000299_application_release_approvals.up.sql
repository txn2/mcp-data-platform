-- 000299: an agent's release, promote or rollback into an application
-- environment only people release into is decided by a person (#2968). A
-- request names the environment (subject application_environment, target)
-- and the move's stamp, so its approval covers that one move.
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_purpose_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_purpose_check
    CHECK (purpose IN ('form_public', 'site_promote', 'site_public', 'site_redirect', 'call_handler', 'call_allowance',
                       'site_application', 'application_identity', 'application_rename', 'script_rename', 'site_folder',
                       'application_release'));
