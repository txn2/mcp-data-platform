-- Data events and approved versions (#2439). A script runs once for each new
-- version of a managed resource or a portal asset, and a run may wait until
-- people approve the version it is about to read.

-- The run that saved a version, empty when a person or an agent did. A script
-- a data event started is not started again by what its own runs saved.
ALTER TABLE resource_versions ADD COLUMN IF NOT EXISTS written_by_run TEXT NOT NULL DEFAULT '';
ALTER TABLE portal_asset_versions ADD COLUMN IF NOT EXISTS written_by_run TEXT NOT NULL DEFAULT '';

-- Every stored file by one name, with whose it is, and every version of one: a
-- resource is mcp:resource:<file_id>, or its address, and an asset
-- mcp:asset:<file_id>. A deleted file is in neither.
CREATE OR REPLACE VIEW stored_files AS
SELECT 'resource'::text AS kind, r.id AS file_id,
       COALESCE(NULLIF(r.original_filename, ''), r.filename) AS name,
       COALESCE((SELECT MAX(v.version) FROM resource_versions v WHERE v.resource_id = r.id), 0) AS version,
       r.uploader_email AS owner_email, r.uri AS address
  FROM resources r
UNION ALL
SELECT 'asset'::text, a.id, a.name, a.current_version, a.owner_email, ''::text
  FROM portal_assets a WHERE a.deleted_at IS NULL;

CREATE OR REPLACE VIEW file_versions AS
SELECT 'resource'::text AS kind, v.resource_id AS file_id, v.version, v.size_bytes, COALESCE(v.content_sha256, '') AS sha256,
       v.uploader_email AS saved_by, v.created_at AS saved_at, v.written_by_run,
       v.mime_type, ''::text AS bucket, v.s3_key AS object_key
  FROM resource_versions v
UNION ALL
SELECT 'asset'::text, v.asset_id, v.version, v.size_bytes, ''::text,
       v.created_by, v.created_at, v.written_by_run,
       v.content_type, v.s3_bucket, v.s3_key
  FROM portal_asset_versions v;

-- One script run for each new version of one file. seen_version is the newest
-- version the handler has dealt with; what it did last, and why a version
-- started no run, are kept beside it.
CREATE TABLE IF NOT EXISTS script_data_handlers (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    script_id      UUID        NOT NULL REFERENCES scripts(id) ON DELETE CASCADE,
    file_kind      TEXT        NOT NULL CHECK (file_kind IN ('resource', 'asset')),
    file_id        TEXT        NOT NULL,
    approvers      TEXT[]      NOT NULL DEFAULT '{}',
    environment    TEXT        NOT NULL DEFAULT '',
    enabled        BOOLEAN     NOT NULL DEFAULT TRUE,
    seen_version   INTEGER     NOT NULL DEFAULT 0,
    last_version   INTEGER     NOT NULL DEFAULT 0,
    last_run_id    TEXT        NOT NULL DEFAULT '',
    last_run_at    TIMESTAMPTZ,
    not_run_count   INTEGER    NOT NULL DEFAULT 0,
    not_run_version INTEGER    NOT NULL DEFAULT 0,
    not_run_at      TIMESTAMPTZ,
    not_run_reason  TEXT       NOT NULL DEFAULT '',
    created_by     TEXT        NOT NULL DEFAULT '',
    updated_by     TEXT        NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (script_id, file_kind, file_id)
);
CREATE INDEX IF NOT EXISTS idx_script_data_handlers_file
    ON script_data_handlers (file_kind, file_id) WHERE enabled;

-- data is the version a run was started for, which the script reads as
-- run.data. data_handlers are the data event handlers that led to the run,
-- through every run a version one of them saved started.
ALTER TABLE script_runs ADD COLUMN IF NOT EXISTS data JSONB;
ALTER TABLE script_runs ADD COLUMN IF NOT EXISTS data_handlers UUID[] NOT NULL DEFAULT '{}';
ALTER TABLE script_runs DROP CONSTRAINT IF EXISTS script_runs_trigger_kind_check;
ALTER TABLE script_runs ADD CONSTRAINT script_runs_trigger_kind_check
    CHECK (trigger_kind IN ('tool', 'schedule', 'portal', 'event', 'watch', 'integration', 'approval', 'data'));
CREATE INDEX IF NOT EXISTS idx_script_runs_data_pending
    ON script_runs (script_id) WHERE trigger_kind = 'data' AND status = 'pending';

-- The version of each file a run is held to. A gated one is a version the
-- script asked to have approved, which is the newest the run may read. While
-- the run is open its versions are kept, whatever the file's history keeps.
CREATE TABLE IF NOT EXISTS script_run_files (
    run_id     TEXT        NOT NULL REFERENCES script_runs(id) ON DELETE CASCADE,
    file_kind  TEXT        NOT NULL CHECK (file_kind IN ('resource', 'asset')),
    file_id    TEXT        NOT NULL,
    version    INTEGER     NOT NULL,
    gated      BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (run_id, file_kind, file_id)
);
CREATE INDEX IF NOT EXISTS idx_script_run_files_file ON script_run_files (file_kind, file_id, version);

-- So is a version a data event handler is still to start a run for.
CREATE OR REPLACE VIEW held_file_versions AS
SELECT f.file_kind AS kind, f.file_id, f.version
  FROM script_run_files f JOIN script_runs r ON r.id = f.run_id
 WHERE r.status IN ('pending', 'running', 'waiting')
UNION ALL
SELECT h.file_kind, h.file_id, v.version
  FROM script_data_handlers h
  JOIN file_versions v ON v.kind = h.file_kind AND v.file_id = h.file_id AND v.version > h.seen_version
 WHERE h.enabled;

-- A request for one version of one file, for one set of approvers. Every run
-- that needs it waits on the one request. decided_as_admin is whether an
-- administrator made the decision, which holds whoever was named to make it.
ALTER TABLE approval_requests ADD COLUMN IF NOT EXISTS file JSONB;
ALTER TABLE approval_requests ADD COLUMN IF NOT EXISTS decided_as_admin BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_subject_kind_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_subject_kind_check
    CHECK (subject_kind IN ('script_version', 'site_release', 'site_environment', 'call', 'application_environment',
                            'application', 'script', 'plan', 'file_version'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_purpose_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_purpose_check
    CHECK (purpose IN ('form_public', 'site_promote', 'site_public', 'site_redirect', 'call_handler', 'call_allowance',
                       'site_application', 'application_identity', 'application_rename', 'script_rename', 'site_folder',
                       'application_release', 'plan_send', 'file_read'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_subject_present;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_subject_present
    CHECK ((subject_kind = 'script_version' AND script_id IS NOT NULL)
        OR (subject_kind = 'site_release' AND site_release_id IS NOT NULL)
        OR (subject_kind = 'site_environment' AND site_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'call' AND call_tool <> '' AND call_connection <> '' AND calls_asked > 0)
        OR (subject_kind = 'application_environment' AND application_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'application' AND application_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'script' AND script_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'plan' AND script_id IS NOT NULL AND run_id <> '' AND plan IS NOT NULL AND expires_at IS NOT NULL)
        OR (subject_kind = 'file_version' AND script_id IS NULL AND version > 0 AND expires_at IS NOT NULL
            AND file->>'kind' IN ('resource', 'asset') AND file->>'id' <> ''));
DROP INDEX IF EXISTS idx_approval_requests_one_pending;
CREATE UNIQUE INDEX idx_approval_requests_one_pending
    ON approval_requests (script_id, purpose, version)
    WHERE status = 'pending' AND subject_kind NOT IN ('plan', 'file_version');
CREATE UNIQUE INDEX IF NOT EXISTS idx_approval_requests_one_pending_file
    ON approval_requests ((file->>'kind'), (file->>'id'), version, approvers)
    WHERE status = 'pending' AND subject_kind = 'file_version';
CREATE INDEX IF NOT EXISTS idx_approval_requests_file
    ON approval_requests ((file->>'kind'), (file->>'id'), version) WHERE subject_kind = 'file_version';

-- The script's page and the handler list show data events beside the rest.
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
