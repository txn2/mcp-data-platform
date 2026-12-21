DROP TABLE IF EXISTS script_plans;

DELETE FROM approval_requests WHERE subject_kind = 'plan';
DROP INDEX IF EXISTS idx_approval_requests_expiry;
DROP INDEX IF EXISTS idx_approval_requests_one_pending;
CREATE UNIQUE INDEX idx_approval_requests_one_pending
    ON approval_requests (script_id, purpose, version) WHERE status = 'pending';
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_subject_present;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_subject_present
    CHECK ((subject_kind = 'script_version' AND script_id IS NOT NULL)
        OR (subject_kind = 'site_release' AND site_release_id IS NOT NULL)
        OR (subject_kind = 'site_environment' AND site_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'call' AND call_tool <> '' AND call_connection <> '' AND calls_asked > 0)
        OR (subject_kind = 'application_environment' AND application_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'application' AND application_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'script' AND script_id IS NOT NULL AND target <> ''));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_purpose_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_purpose_check
    CHECK (purpose IN ('form_public', 'site_promote', 'site_public', 'site_redirect', 'call_handler', 'call_allowance',
                       'site_application', 'application_identity', 'application_rename', 'script_rename', 'site_folder',
                       'application_release'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_subject_kind_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_subject_kind_check
    CHECK (subject_kind IN ('script_version', 'site_release', 'site_environment', 'call', 'application_environment',
                            'application', 'script'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_status_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_status_check
    CHECK (status IN ('pending', 'approved', 'denied', 'withdrawn'));
ALTER TABLE approval_requests DROP COLUMN IF EXISTS expires_at;
ALTER TABLE approval_requests DROP COLUMN IF EXISTS plan;
ALTER TABLE approval_requests DROP COLUMN IF EXISTS run_id;

UPDATE script_runs SET trigger_kind = 'tool' WHERE trigger_kind = 'approval';
UPDATE script_runs SET status = 'canceled', error = 'ended by a downgrade: this version has no plan runs'
 WHERE status IN ('waiting', 'approved', 'declined', 'withdrawn', 'expired');
DROP INDEX IF EXISTS idx_script_runs_exclusive_open;
CREATE UNIQUE INDEX idx_script_runs_exclusive_open
    ON script_runs(script_id)
    WHERE exclusive AND status IN ('pending', 'running');
DROP INDEX IF EXISTS idx_script_runs_schedule_open;
CREATE UNIQUE INDEX idx_script_runs_schedule_open
    ON script_runs(schedule_id)
    WHERE schedule_id IS NOT NULL AND status IN ('pending', 'running');
UPDATE script_runs SET schedule_id = NULL WHERE continues_run_id IS NOT NULL;
DROP INDEX IF EXISTS idx_script_runs_schedule_fire;
CREATE UNIQUE INDEX idx_script_runs_schedule_fire
    ON script_runs(schedule_id, fire_time)
    WHERE schedule_id IS NOT NULL;
DROP INDEX IF EXISTS idx_script_runs_waiting;
DROP INDEX IF EXISTS idx_script_runs_continues;
ALTER TABLE script_runs DROP CONSTRAINT IF EXISTS script_runs_trigger_kind_check;
ALTER TABLE script_runs ADD CONSTRAINT script_runs_trigger_kind_check
    CHECK (trigger_kind IN ('tool', 'schedule', 'portal', 'event', 'watch', 'integration'));
ALTER TABLE script_runs DROP CONSTRAINT IF EXISTS script_runs_status_check;
ALTER TABLE script_runs ADD CONSTRAINT script_runs_status_check
    CHECK (status IN ('pending', 'running', 'succeeded', 'failed', 'skipped_overlap', 'canceled', 'skipped_backlog'));
ALTER TABLE script_runs DROP COLUMN IF EXISTS continues_run_id;
ALTER TABLE script_runs DROP COLUMN IF EXISTS request_id;

ALTER TABLE call_handlers DROP CONSTRAINT IF EXISTS call_handlers_plan_check;
ALTER TABLE call_handlers DROP COLUMN IF EXISTS plan_margin;
ALTER TABLE call_handlers DROP COLUMN IF EXISTS plan;
