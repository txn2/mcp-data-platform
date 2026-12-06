ALTER TABLE user_notification_prefs
    ADD COLUMN IF NOT EXISTS mode TEXT NOT NULL DEFAULT 'immediate'
        CHECK (mode IN ('off', 'immediate', 'daily')),
    ADD COLUMN IF NOT EXISTS shares_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS comments_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS mentions_enabled BOOLEAN NOT NULL DEFAULT TRUE;

UPDATE user_notification_prefs
   SET mode = CASE
                WHEN NOT EXISTS (SELECT 1 FROM jsonb_each_text(category_modes) e WHERE e.value <> 'off')
                     AND category_modes <> '{}'::jsonb THEN 'off'
                WHEN EXISTS (SELECT 1 FROM jsonb_each_text(category_modes) e WHERE e.value = 'daily') THEN 'daily'
                ELSE 'immediate'
              END,
       shares_enabled   = COALESCE(category_modes ->> 'share', 'immediate') <> 'off',
       comments_enabled = COALESCE(category_modes ->> 'comment', 'immediate') <> 'off',
       mentions_enabled = COALESCE(category_modes ->> 'mention', 'immediate') <> 'off';

ALTER TABLE user_notification_prefs DROP COLUMN IF EXISTS category_modes;

DROP INDEX IF EXISTS idx_notifications_recipient_visible;
ALTER TABLE notifications DROP COLUMN IF EXISTS visible_at;
DELETE FROM notifications WHERE status = 'inbox';
ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_status_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_status_check
    CHECK (status IN ('pending', 'sending', 'sent', 'failed'));
