-- Messages to people by name (#3044): a notification of kind 'message' is
-- addressed to a person, not to a channel, and carries a document as a
-- channel post does.

-- A run's page lists the messages that run sent. The index a channel's posts
-- are read by covers only rows sent to a channel.
CREATE INDEX IF NOT EXISTS idx_notifications_message_run
    ON notifications ((payload->'document'->'source'->>'run_id'))
    WHERE channel IS NULL AND payload->>'kind' = 'message';

-- What one person sent in the last hour, which the hourly cap counts.
CREATE INDEX IF NOT EXISTS idx_notifications_message_actor
    ON notifications ((payload->>'actor'), created_at DESC)
    WHERE channel IS NULL AND payload->>'kind' = 'message';

-- A person who turned every kind of email off, or takes every kind in the
-- daily digest, chose that for kinds added later too. Everyone else is
-- emailed a message at once, the default every category starts with.
UPDATE user_notification_prefs
   SET category_modes = category_modes || '{"message": "off"}'::jsonb
 WHERE NOT category_modes ? 'message'
   AND (SELECT COUNT(*) FROM jsonb_each_text(category_modes) e WHERE e.value = 'off') >= 10
   AND NOT EXISTS (SELECT 1 FROM jsonb_each_text(category_modes) e WHERE e.value <> 'off');

UPDATE user_notification_prefs
   SET category_modes = category_modes || '{"message": "daily"}'::jsonb
 WHERE NOT category_modes ? 'message'
   AND (SELECT COUNT(*) FROM jsonb_each_text(category_modes) e WHERE e.value = 'daily') >= 10
   AND NOT EXISTS (SELECT 1 FROM jsonb_each_text(category_modes) e WHERE e.value <> 'daily');
