DROP TRIGGER IF EXISTS trg_portal_threads_live ON portal_threads;
DROP TRIGGER IF EXISTS trg_portal_thread_events_live ON portal_thread_events;
DROP TRIGGER IF EXISTS trg_notifications_live_changed ON notifications;
DROP TRIGGER IF EXISTS trg_notifications_live_new ON notifications;
DROP FUNCTION IF EXISTS portal_live_thread();
DROP FUNCTION IF EXISTS portal_live_thread_event();
DROP FUNCTION IF EXISTS portal_live_thread_changed(portal_threads);
DROP FUNCTION IF EXISTS portal_live_notification();
