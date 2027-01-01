-- The release before knows of no such notifications and of no desktop alerts.
DELETE FROM notifications WHERE category = 'assigned';
UPDATE user_notification_prefs SET category_modes = category_modes - 'assigned' WHERE category_modes ? 'assigned';
DROP INDEX IF EXISTS idx_notifications_assigned_call;
DROP TABLE IF EXISTS notification_desktop_alerts;
