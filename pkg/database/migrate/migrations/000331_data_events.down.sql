-- Reverses 000331. A script's data event handlers and the requests they led to
-- are gone, and a run that waits on one ends.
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

DELETE FROM approval_requests WHERE subject_kind = 'file_version';
DROP INDEX IF EXISTS idx_approval_requests_file;
DROP INDEX IF EXISTS idx_approval_requests_one_pending_file;
DROP INDEX IF EXISTS idx_approval_requests_one_pending;
CREATE UNIQUE INDEX idx_approval_requests_one_pending
    ON approval_requests (script_id, purpose, version) WHERE status = 'pending' AND subject_kind <> 'plan';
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
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_purpose_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_purpose_check
    CHECK (purpose IN ('form_public', 'site_promote', 'site_public', 'site_redirect', 'call_handler', 'call_allowance',
                       'site_application', 'application_identity', 'application_rename', 'script_rename', 'site_folder',
                       'application_release', 'plan_send'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_subject_kind_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_subject_kind_check
    CHECK (subject_kind IN ('script_version', 'site_release', 'site_environment', 'call', 'application_environment',
                            'application', 'script', 'plan'));
ALTER TABLE approval_requests DROP COLUMN IF EXISTS decided_as_admin;
ALTER TABLE approval_requests DROP COLUMN IF EXISTS file;

UPDATE script_runs SET status = 'canceled', finished_at = NOW(), error = 'ended by a downgrade: this version waits for no approved file'
 WHERE status = 'waiting' AND NOT EXISTS (SELECT 1 FROM approval_requests a WHERE a.id = script_runs.request_id);
UPDATE script_runs SET trigger_kind = 'tool' WHERE trigger_kind = 'data';
DROP VIEW IF EXISTS held_file_versions;
DROP TABLE IF EXISTS script_run_files;
DROP INDEX IF EXISTS idx_script_runs_data_pending;
ALTER TABLE script_runs DROP CONSTRAINT IF EXISTS script_runs_trigger_kind_check;
ALTER TABLE script_runs ADD CONSTRAINT script_runs_trigger_kind_check
    CHECK (trigger_kind IN ('tool', 'schedule', 'portal', 'event', 'watch', 'integration', 'approval'));
ALTER TABLE script_runs DROP COLUMN IF EXISTS data_handlers;
ALTER TABLE script_runs DROP COLUMN IF EXISTS data;

DROP TABLE IF EXISTS script_data_handlers;
DROP VIEW IF EXISTS file_versions;
DROP VIEW IF EXISTS stored_files;
ALTER TABLE portal_asset_versions DROP COLUMN IF EXISTS written_by_run;
ALTER TABLE resource_versions DROP COLUMN IF EXISTS written_by_run;
