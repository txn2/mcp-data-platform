-- Plan runs (#2438): a run whose writes a policy plans works them out before
-- sending any. Over a policy's limit it ends waiting on an approval request,
-- and the approval starts a second run that sends what was approved.

-- A policy decides each call as it is made, or plans the whole run. The
-- margin is how much more than was approved a script that runs again may
-- send, in percent.
ALTER TABLE call_handlers ADD COLUMN IF NOT EXISTS plan BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE call_handlers ADD COLUMN IF NOT EXISTS plan_margin INTEGER NOT NULL DEFAULT 0;
ALTER TABLE call_handlers DROP CONSTRAINT IF EXISTS call_handlers_plan_check;
ALTER TABLE call_handlers ADD CONSTRAINT call_handlers_plan_check
    CHECK (plan_margin BETWEEN 0 AND 100 AND (plan OR plan_margin = 0) AND (NOT plan OR kind = 'policy'));

-- waiting is open: the run did its work and waits on request_id. The four
-- after it are how a waiting run ends, by what came of the request.
-- continues_run_id is the run an approval started a run for; one run answers
-- one approval.
ALTER TABLE script_runs ADD COLUMN IF NOT EXISTS request_id TEXT;
ALTER TABLE script_runs ADD COLUMN IF NOT EXISTS continues_run_id TEXT REFERENCES script_runs(id) ON DELETE SET NULL;
ALTER TABLE script_runs DROP CONSTRAINT IF EXISTS script_runs_status_check;
ALTER TABLE script_runs ADD CONSTRAINT script_runs_status_check
    CHECK (status IN ('pending', 'running', 'succeeded', 'failed', 'skipped_overlap', 'canceled', 'skipped_backlog',
                      'waiting', 'approved', 'declined', 'withdrawn', 'expired'));
ALTER TABLE script_runs DROP CONSTRAINT IF EXISTS script_runs_trigger_kind_check;
ALTER TABLE script_runs ADD CONSTRAINT script_runs_trigger_kind_check
    CHECK (trigger_kind IN ('tool', 'schedule', 'portal', 'event', 'watch', 'integration', 'approval'));
CREATE UNIQUE INDEX IF NOT EXISTS idx_script_runs_continues
    ON script_runs(continues_run_id) WHERE continues_run_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_script_runs_waiting
    ON script_runs(request_id) WHERE status = 'waiting';

-- A waiting run is open, so a schedule's next fires are skipped while its
-- plan waits, and an exclusive script starts no other run. The run that sends
-- the plan keeps the schedule and the fire of the one it continues, so no fire
-- starts beside it: a fire is one run and those that continue it.
DROP INDEX IF EXISTS idx_script_runs_schedule_fire;
CREATE UNIQUE INDEX idx_script_runs_schedule_fire
    ON script_runs(schedule_id, fire_time)
    WHERE schedule_id IS NOT NULL AND continues_run_id IS NULL;
DROP INDEX IF EXISTS idx_script_runs_schedule_open;
CREATE UNIQUE INDEX idx_script_runs_schedule_open
    ON script_runs(schedule_id)
    WHERE schedule_id IS NOT NULL AND status IN ('pending', 'running', 'waiting');
DROP INDEX IF EXISTS idx_script_runs_exclusive_open;
CREATE UNIQUE INDEX idx_script_runs_exclusive_open
    ON script_runs(script_id)
    WHERE exclusive AND status IN ('pending', 'running', 'waiting');

-- A request for a plan names its run and holds the plan's counts, never a
-- body. It expires; no other request does.
ALTER TABLE approval_requests ADD COLUMN IF NOT EXISTS run_id TEXT NOT NULL DEFAULT '';
ALTER TABLE approval_requests ADD COLUMN IF NOT EXISTS plan JSONB;
ALTER TABLE approval_requests ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ;
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_status_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_status_check
    CHECK (status IN ('pending', 'approved', 'denied', 'withdrawn', 'expired'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_subject_kind_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_subject_kind_check
    CHECK (subject_kind IN ('script_version', 'site_release', 'site_environment', 'call', 'application_environment',
                            'application', 'script', 'plan'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_purpose_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_purpose_check
    CHECK (purpose IN ('form_public', 'site_promote', 'site_public', 'site_redirect', 'call_handler', 'call_allowance',
                       'site_application', 'application_identity', 'application_rename', 'script_rename', 'site_folder',
                       'application_release', 'plan_send'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_subject_present;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_subject_present
    CHECK ((subject_kind = 'script_version' AND script_id IS NOT NULL)
        OR (subject_kind = 'site_release' AND site_release_id IS NOT NULL)
        OR (subject_kind = 'site_environment' AND site_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'call' AND call_tool <> '' AND call_connection <> '' AND calls_asked > 0)
        OR (subject_kind = 'application_environment' AND application_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'application' AND application_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'script' AND script_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'plan' AND script_id IS NOT NULL AND run_id <> '' AND plan IS NOT NULL AND expires_at IS NOT NULL));
-- Two runs of one version may each wait on a plan.
DROP INDEX IF EXISTS idx_approval_requests_one_pending;
CREATE UNIQUE INDEX idx_approval_requests_one_pending
    ON approval_requests (script_id, purpose, version) WHERE status = 'pending' AND subject_kind <> 'plan';
CREATE INDEX IF NOT EXISTS idx_approval_requests_expiry
    ON approval_requests (expires_at) WHERE status = 'pending' AND expires_at IS NOT NULL;

-- A plan's recorded effects, in order, sealed with the platform's key and
-- bound to the request. They are deleted when the request ends or the plan
-- has been sent; sending and sent say how far a send got, so one that was
-- interrupted is never sent twice.
CREATE TABLE IF NOT EXISTS script_plans (
    request_id  TEXT        PRIMARY KEY,
    run_id      TEXT        NOT NULL REFERENCES script_runs(id) ON DELETE CASCADE,
    mode        TEXT        NOT NULL CHECK (mode IN ('exact', 'rerun')),
    sha256      TEXT        NOT NULL,
    effects     TEXT,
    limits      JSONB       NOT NULL DEFAULT '{}',
    handlers    TEXT[]      NOT NULL DEFAULT '{}',
    sending     INTEGER     NOT NULL DEFAULT 0,
    sent        INTEGER     NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ended_at    TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_script_plans_run ON script_plans(run_id);
CREATE INDEX IF NOT EXISTS idx_script_plans_kept ON script_plans(created_at) WHERE effects IS NOT NULL;
