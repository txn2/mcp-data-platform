DROP TRIGGER IF EXISTS trg_script_webhook_handlers_changed ON script_webhook_handlers;
CREATE TRIGGER trg_script_webhook_handlers_changed
    AFTER INSERT OR UPDATE OR DELETE ON script_webhook_handlers
    FOR EACH STATEMENT
    EXECUTE FUNCTION scripts_event_source_changed();

ALTER TABLE script_webhook_handlers
    DROP COLUMN IF EXISTS not_run_count,
    DROP COLUMN IF EXISTS not_run_event,
    DROP COLUMN IF EXISTS not_run_received_at,
    DROP COLUMN IF EXISTS not_run_reason;
