-- 000439: something that happens in a project starts an automation (#3740).
--
-- Rolling upgrade: everything here is added, and the previous release reads and
-- writes what it did. A change that a replica of that release makes starts
-- nothing, and that release cannot show a handler of this kind, so add the
-- first one when every replica runs this release.

-- One script, run for what happens in one project, in it and the projects under
-- it, or, with no project, in every project. set_by is who added it, turned it
-- on or changed it last: their right to have it is looked at for each run, and
-- stopped says why it was turned off when that right was gone. set_roles is the
-- roles they had then, for an identity the directory does not know, a key. The
-- rest is what came of the last events that started no run.
CREATE TABLE IF NOT EXISTS script_project_handlers (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    script_id      UUID        NOT NULL REFERENCES scripts (id) ON DELETE CASCADE,
    project_id     TEXT        REFERENCES projects (id) ON DELETE CASCADE,
    sub_projects   BOOLEAN     NOT NULL DEFAULT FALSE,
    events         TEXT[]      NOT NULL CHECK (cardinality(events) > 0),
    only_when      JSONB       NOT NULL DEFAULT '[]',
    environment    TEXT        NOT NULL DEFAULT '',
    enabled        BOOLEAN     NOT NULL DEFAULT TRUE,
    set_by         TEXT        NOT NULL DEFAULT '',
    set_roles      TEXT[]      NOT NULL DEFAULT '{}',
    stopped        TEXT        NOT NULL DEFAULT '',
    not_run_count  INTEGER     NOT NULL DEFAULT 0,
    not_run_at     TIMESTAMPTZ,
    not_run_why    TEXT        NOT NULL DEFAULT '',
    not_run_reason TEXT        NOT NULL DEFAULT '',
    created_by     TEXT        NOT NULL DEFAULT '',
    updated_by     TEXT        NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_script_project_handlers_script ON script_project_handlers (script_id);
CREATE INDEX IF NOT EXISTS idx_script_project_handlers_project ON script_project_handlers (project_id);

-- What happened, once for each handler that runs for it, written in the
-- transaction of the change: a change that is refused leaves nothing, and a
-- platform that stops before it started the run finds it when it is back. call_id
-- is the call the change was part of, run_id the run that made it. A handler is
-- named without a reference, so deleting one never waits for a change, nor a
-- change for it. Rows are read by the platform alone, and go when they are dealt
-- with.
CREATE TABLE IF NOT EXISTS project_handler_events (
    id           BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    handler_id   UUID        NOT NULL,
    call_id      TEXT        NOT NULL,
    event        TEXT        NOT NULL,
    action       TEXT        NOT NULL,
    project_id   TEXT        NOT NULL,
    change_id    BIGINT,
    subject_kind TEXT        NOT NULL DEFAULT '',
    subject_id   TEXT        NOT NULL DEFAULT '',
    item_id      TEXT        NOT NULL DEFAULT '',
    from_value   TEXT        NOT NULL DEFAULT '',
    to_value     TEXT        NOT NULL DEFAULT '',
    value_before TEXT        NOT NULL DEFAULT '',
    value_after  TEXT        NOT NULL DEFAULT '',
    actor        TEXT        NOT NULL DEFAULT '',
    by_agent     BOOLEAN     NOT NULL DEFAULT FALSE,
    run_id       TEXT        NOT NULL DEFAULT '',
    changed_at   TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS idx_project_handler_events_call ON project_handler_events (handler_id, call_id);

-- The handlers that run for one of the things in happened when it is in the
-- project named, each with the first of them it runs for.
CREATE OR REPLACE FUNCTION project_handlers_for(named TEXT, happened TEXT[]) RETURNS TABLE (handler_id UUID, event TEXT) AS $$
    WITH RECURSIVE up(id, parent_id, depth) AS (
        SELECT p.id, p.parent_id, 0 FROM projects p WHERE p.id = named
        UNION ALL
        SELECT p.id, p.parent_id, up.depth + 1 FROM projects p JOIN up ON p.id = up.parent_id WHERE up.depth < 16
    )
    SELECT h.id, e.event
      FROM script_project_handlers h
     CROSS JOIN LATERAL (SELECT k.event FROM unnest(happened) WITH ORDINALITY AS k(event, n) WHERE k.event = ANY (h.events) ORDER BY k.n LIMIT 1) e
     WHERE h.enabled
       AND (h.project_id IS NULL OR h.project_id = named OR (h.sub_projects AND h.project_id IN (SELECT up.id FROM up)));
$$ LANGUAGE sql STABLE;

-- The epics and work items that are late, so one becomes late once however many
-- replicas look.
CREATE TABLE IF NOT EXISTS project_work_late (
    item_id TEXT        PRIMARY KEY,
    since   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- The run of an automation that changed what a budget is compared with, so that
-- the budget it used up does not start it again. It is said in the transaction of
-- the change; the previous release says none.
ALTER TABLE project_budget_changes ADD COLUMN IF NOT EXISTS run_id TEXT NOT NULL DEFAULT COALESCE(current_setting('platform.run_id', TRUE), '');
ALTER TABLE project_budget_due ADD COLUMN IF NOT EXISTS run_id TEXT NOT NULL DEFAULT '';

-- project_event is what happened, which the script reads as run.project_event.
ALTER TABLE script_runs ADD COLUMN IF NOT EXISTS project_event JSONB;
ALTER TABLE script_runs DROP CONSTRAINT IF EXISTS script_runs_trigger_kind_check;
ALTER TABLE script_runs ADD CONSTRAINT script_runs_trigger_kind_check
    CHECK (trigger_kind IN ('tool', 'schedule', 'portal', 'event', 'watch', 'integration', 'approval', 'data', 'project'));
CREATE INDEX IF NOT EXISTS idx_script_runs_project_pending
    ON script_runs (script_id) WHERE trigger_kind = 'project' AND status = 'pending';

-- The projects a run was started for: what the limit of runs in an hour counts,
-- and what a project's page shows of a handler.
CREATE TABLE IF NOT EXISTS script_project_runs (
    run_id     TEXT        NOT NULL REFERENCES script_runs (id) ON DELETE CASCADE,
    project_id TEXT        NOT NULL,
    handler_id UUID        NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (run_id, project_id)
);
CREATE INDEX IF NOT EXISTS idx_script_project_runs_project ON script_project_runs (project_id, started_at);
CREATE INDEX IF NOT EXISTS idx_script_project_runs_handler ON script_project_runs (handler_id, project_id, started_at DESC);

-- The script's page and the handler list show the new kind beside the rest.
CREATE OR REPLACE VIEW script_handlers AS
SELECT e.id, 'endpoint'::text AS kind,
       CASE WHEN s.is_form THEN 'form' ELSE 'endpoint' END AS type,
       e.script_id, e.name AS target, e.enabled, e.created_by, e.created_at
  FROM script_endpoints e JOIN scripts s ON s.id = e.script_id
UNION ALL
SELECT c.id, 'schedule'::text, 'schedule'::text,
       c.script_id, c.cron_spec || ' ' || c.timezone, c.enabled, c.created_by, c.created_at
  FROM script_schedules c
UNION ALL
SELECT w.id, 'webhook'::text, 'webhook'::text,
       w.script_id, w.source, w.enabled, w.created_by, w.created_at
  FROM script_webhook_handlers w
UNION ALL
SELECT d.id, 'data'::text, 'data'::text,
       d.script_id, COALESCE(f.name, 'A deleted file'), d.enabled, d.created_by, d.created_at
  FROM script_data_handlers d LEFT JOIN stored_files f ON f.kind = d.file_kind AND f.file_id = d.file_id
UNION ALL
SELECT p.id, 'project'::text, 'project'::text,
       p.script_id, COALESCE(j.name, 'Every project'), p.enabled, p.created_by, p.created_at
  FROM script_project_handlers p LEFT JOIN projects j ON j.id = p.project_id
UNION ALL
SELECT h.id, 'policy'::text, 'policy'::text,
       h.script_id, h.connection || ' ' || array_to_string(h.operations, ', '), h.enabled, h.created_by, h.created_at
  FROM call_handlers h WHERE h.kind = 'policy'
UNION ALL
SELECT h.id, 'transform'::text, 'transform'::text,
       h.script_id, h.connection || ' ' || array_to_string(h.operations, ', '), h.enabled, h.created_by, h.created_at
  FROM call_handlers h WHERE h.kind = 'transform'
UNION ALL
SELECT h.id, 'watch'::text, 'watch'::text,
       h.script_id, h.connection || ' ' || array_to_string(h.operations, ', '), h.enabled, h.created_by, h.created_at
  FROM call_handlers h WHERE h.kind = 'watch'
UNION ALL
SELECT b.id, 'integration'::text, 'integration'::text,
       b.script_id, b.operation, TRUE, b.created_by, b.created_at
  FROM integration_bindings b;
