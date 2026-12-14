UPDATE user_notification_prefs SET category_modes = category_modes - 'message' WHERE category_modes ? 'message';
DROP INDEX IF EXISTS idx_notifications_message_actor;
DROP INDEX IF EXISTS idx_notifications_message_run;
