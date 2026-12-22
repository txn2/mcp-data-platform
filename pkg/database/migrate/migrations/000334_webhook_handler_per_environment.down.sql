-- 000334 down: one webhook handler per (script, source) again. Of a script's
-- handlers for one source, the one in the last environment ('') is kept, else
-- the oldest; the others are removed.
DELETE FROM script_webhook_handlers w
 USING script_webhook_handlers k
 WHERE k.script_id = w.script_id AND k.source = w.source AND k.id <> w.id
   AND (k.environment = '' AND w.environment <> ''
        OR (k.environment <> '') = (w.environment <> '') AND (k.created_at, k.id) < (w.created_at, w.id));

DROP INDEX IF EXISTS idx_script_webhook_handlers_per_environment;
ALTER TABLE script_webhook_handlers ADD CONSTRAINT script_webhook_handlers_script_id_source_key UNIQUE (script_id, source);

DROP TRIGGER IF EXISTS trg_script_webhook_handlers_changed ON script_webhook_handlers;
CREATE TRIGGER trg_script_webhook_handlers_changed
    AFTER INSERT OR DELETE OR UPDATE OF script_id, source, enabled ON script_webhook_handlers
    FOR EACH STATEMENT
    EXECUTE FUNCTION scripts_event_source_changed();
