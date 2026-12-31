-- Reverses 000439. A script's project handlers are gone, and so is what a run
-- was told of a project; the runs stay, as if a tool had started them.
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

UPDATE script_runs SET trigger_kind = 'tool' WHERE trigger_kind = 'project';
DROP TABLE IF EXISTS script_project_runs;
DROP INDEX IF EXISTS idx_script_runs_project_pending;
ALTER TABLE script_runs DROP CONSTRAINT IF EXISTS script_runs_trigger_kind_check;
ALTER TABLE script_runs ADD CONSTRAINT script_runs_trigger_kind_check
    CHECK (trigger_kind IN ('tool', 'schedule', 'portal', 'event', 'watch', 'integration', 'approval', 'data'));
ALTER TABLE script_runs DROP COLUMN IF EXISTS project_event;
ALTER TABLE project_budget_due DROP COLUMN IF EXISTS run_id;
ALTER TABLE project_budget_changes DROP COLUMN IF EXISTS run_id;
DROP TABLE IF EXISTS project_work_late;
DROP FUNCTION IF EXISTS project_handlers_for(TEXT, TEXT[]);
DROP TABLE IF EXISTS project_handler_events;
DROP TABLE IF EXISTS script_project_handlers;
