-- 000326: the last event a webhook handler could not start a run for (#3193).
--
-- An event whose run could not be created left a line in the server log and
-- nothing a script's owner could read. The handler's own row keeps how many
-- events that has happened to since the last run it started, and the last of
-- them: its id, when it was received and the reason. One handler keeps one
-- reason and one count, so a flood of events adds no rows. not_run_count is 0
-- on a handler whose last event started a run.
ALTER TABLE script_webhook_handlers
    ADD COLUMN IF NOT EXISTS not_run_count INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS not_run_event TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS not_run_received_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS not_run_reason TEXT NOT NULL DEFAULT '';

-- Every replica drops its source-to-scripts map when this trigger fires
-- (000230, 000247). Recording an event changes no binding, so only the columns
-- the map is read from fire it.
DROP TRIGGER IF EXISTS trg_script_webhook_handlers_changed ON script_webhook_handlers;
CREATE TRIGGER trg_script_webhook_handlers_changed
    AFTER INSERT OR DELETE OR UPDATE OF script_id, source, enabled ON script_webhook_handlers
    FOR EACH STATEMENT
    EXECUTE FUNCTION scripts_event_source_changed();
