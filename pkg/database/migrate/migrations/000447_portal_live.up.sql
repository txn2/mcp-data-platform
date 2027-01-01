-- 000447: what an open portal page is told as it happens (#3601).
--
-- A trigger says on the channel portal_live that something changed, in the
-- transaction of the change, so that whatever writes it is heard: this release,
-- the one before it during an upgrade, a tool, a worker. It says ids, the
-- address of whose Inbox it is and how long the Inbox still waits to show it, and
-- no text. Every replica listens and decides for each open page.

CREATE OR REPLACE FUNCTION portal_live_notification() RETURNS TRIGGER AS $$
BEGIN
    -- A row to a channel is in nobody's Inbox. A NOTIFY that is too long would
    -- refuse the change itself, so an address is cut where none is that long.
    IF NEW.recipient LIKE 'channel:%' THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'INSERT' OR NEW.visible_at IS DISTINCT FROM OLD.visible_at THEN
        PERFORM pg_notify('portal_live', json_build_object('to', LEFT(NEW.recipient, 1000), 'note', NEW.id,
            'wait_ms', GREATEST(0, CEIL(EXTRACT(EPOCH FROM NEW.visible_at - clock_timestamp()) * 1000))::BIGINT)::TEXT);
    ELSE
        -- Marking many as read says it once.
        PERFORM pg_notify('portal_live', json_build_object('to', LEFT(NEW.recipient, 1000))::TEXT);
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_notifications_live_new ON notifications;
CREATE TRIGGER trg_notifications_live_new AFTER INSERT ON notifications
    FOR EACH ROW EXECUTE FUNCTION portal_live_notification();
DROP TRIGGER IF EXISTS trg_notifications_live_changed ON notifications;
CREATE TRIGGER trg_notifications_live_changed AFTER UPDATE OF read_at, visible_at ON notifications
    FOR EACH ROW WHEN (OLD.read_at IS DISTINCT FROM NEW.read_at OR OLD.visible_at IS DISTINCT FROM NEW.visible_at)
    EXECUTE FUNCTION portal_live_notification();

-- What a discussion is about is in the column named after its target_type. It is
-- read by that name, so a type that is added later is told too.
CREATE OR REPLACE FUNCTION portal_live_thread_changed(t portal_threads) RETURNS VOID AS $$
DECLARE
    about TEXT := to_jsonb(t) ->> (t.target_type || '_id');
BEGIN
    IF about IS NOT NULL THEN
        PERFORM pg_notify('portal_live', json_build_object('on', t.target_type || ':' || about, 'thread', t.id)::TEXT);
    END IF;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION portal_live_thread_event() RETURNS TRIGGER AS $$
DECLARE
    t portal_threads%ROWTYPE;
BEGIN
    SELECT * INTO t FROM portal_threads WHERE id = CASE WHEN TG_OP = 'DELETE' THEN OLD.thread_id ELSE NEW.thread_id END;
    -- A thread that goes with its messages has nobody left to tell.
    IF FOUND THEN
        PERFORM portal_live_thread_changed(t);
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_portal_thread_events_live ON portal_thread_events;
CREATE TRIGGER trg_portal_thread_events_live AFTER INSERT OR UPDATE OF body, metadata, deleted_at OR DELETE ON portal_thread_events
    FOR EACH ROW EXECUTE FUNCTION portal_live_thread_event();

CREATE OR REPLACE FUNCTION portal_live_thread() RETURNS TRIGGER AS $$
BEGIN
    PERFORM portal_live_thread_changed(NEW);
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_portal_threads_live ON portal_threads;
CREATE TRIGGER trg_portal_threads_live AFTER UPDATE OF status, visibility, validation_state, deleted_at ON portal_threads
    FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status OR OLD.visibility IS DISTINCT FROM NEW.visibility
        OR OLD.validation_state IS DISTINCT FROM NEW.validation_state OR OLD.deleted_at IS DISTINCT FROM NEW.deleted_at)
    EXECUTE FUNCTION portal_live_thread();
