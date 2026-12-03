DROP TRIGGER IF EXISTS platform_settings_personas_changed ON platform_settings;
DROP TRIGGER IF EXISTS users_people_changed ON users;
DROP TRIGGER IF EXISTS user_aliases_changed ON user_aliases;
DROP TRIGGER IF EXISTS user_personas_changed ON user_personas;
DROP FUNCTION IF EXISTS people_changed_notify();
ALTER TABLE audit_logs
    DROP COLUMN IF EXISTS signed_in_subject,
    DROP COLUMN IF EXISTS signed_in_email,
    DROP COLUMN IF EXISTS allowed_by,
    DROP COLUMN IF EXISTS personas;
ALTER TABLE user_notification_prefs DROP COLUMN IF EXISTS notify_email;
ALTER TABLE users
    DROP COLUMN IF EXISTS no_access_at,
    DROP COLUMN IF EXISTS no_access_by,
    DROP COLUMN IF EXISTS no_access,
    DROP COLUMN IF EXISTS primary_email;
DROP TABLE IF EXISTS user_aliases;
DROP TABLE IF EXISTS user_personas;
