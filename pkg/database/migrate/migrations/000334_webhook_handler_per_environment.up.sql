-- 000334: a script's webhook handlers, one per source and environment (#3255).
--
-- A script held at most one webhook handler for a source (UNIQUE(script_id,
-- source), 000247), so inside an application the source ran in one
-- environment only. A handler is now one per (script, source, environment):
-- dev and prod each process the source's events with their own release,
-- variables and schema, and are turned on, off and deleted apart.
--
-- '' always names the application's last environment (and a script in no
-- application). A handler that names the last environment by name is written
-- as '' first, so the two spellings of one environment cannot become two
-- handlers. Each handler keeps its id, its environment and whether it is on.
--
-- Rolling upgrade: the previous release binds a handler with ON CONFLICT
-- (script_id, source), which names the constraint dropped here, so during a
-- rolling upgrade an older replica's handler_set kind=webhook is refused until
-- the rollout ends. script_runs and idx_script_runs_event_once are unchanged,
-- and the run of an event for a handler in a named environment carries the
-- event id followed by "@<environment>", so one event starts at most one run
-- per handler. An event id that itself holds "@" is kept, for the last
-- environment, with a trailing "@" (runstate.EventKey), so a sender cannot
-- pick an id that takes another environment's run.
--
-- Event delivery during the rollout: an older replica knows one handler per
-- (script, source). Once a script has a second handler for a source, an
-- older replica that receives one of its events may run it in the other
-- environment under the event's own id, which is the last environment's key,
-- so that event does not run in the last environment. Add a source's handler
-- in a second environment after every replica runs this release. A
-- redelivery of an event whose id holds "@" during the rollout may start one
-- more run of it.
UPDATE script_webhook_handlers w
   SET environment = ''
  FROM application_parts p
  JOIN application_environments e ON e.application_id = p.application_id
 WHERE p.kind = 'script' AND p.part_id = w.script_id::text
   AND w.environment <> ''
   AND e.name = w.environment
   AND e.position = (SELECT MAX(x.position) FROM application_environments x WHERE x.application_id = p.application_id);

ALTER TABLE script_webhook_handlers DROP CONSTRAINT IF EXISTS script_webhook_handlers_script_id_source_key;
CREATE UNIQUE INDEX IF NOT EXISTS idx_script_webhook_handlers_per_environment
    ON script_webhook_handlers (script_id, source, environment);

-- Every replica drops its source-to-handlers map when this trigger fires; the
-- map now carries each handler's environment, so moving one fires it too.
DROP TRIGGER IF EXISTS trg_script_webhook_handlers_changed ON script_webhook_handlers;
CREATE TRIGGER trg_script_webhook_handlers_changed
    AFTER INSERT OR DELETE OR UPDATE OF script_id, source, enabled, environment ON script_webhook_handlers
    FOR EACH STATEMENT
    EXECUTE FUNCTION scripts_event_source_changed();
