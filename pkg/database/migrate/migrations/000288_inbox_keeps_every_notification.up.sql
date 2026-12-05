-- The Inbox keeps every notification, emailed or not (#2906).
--
-- A notification addressed to a person is written whatever their email
-- preferences say. A row whose category the person turned off for email is
-- status 'inbox': the mail worker never claims it and the administrators'
-- delivery history does not list it, but the person's Inbox does.
ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_status_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_status_check
    CHECK (status IN ('pending', 'sending', 'sent', 'failed', 'inbox'));

-- When the Inbox shows a row. A status change's notice waits out the undo
-- window (#2908) and is dropped if the change is undone; every other row is
-- shown when it is written, a digest row included, whose email waits for
-- the digest hour in scheduled_for.
ALTER TABLE notifications ADD COLUMN IF NOT EXISTS visible_at TIMESTAMPTZ;
UPDATE notifications SET visible_at = created_at WHERE visible_at IS NULL;
ALTER TABLE notifications ALTER COLUMN visible_at SET DEFAULT NOW();
ALTER TABLE notifications ALTER COLUMN visible_at SET NOT NULL;

-- A person's Inbox, newest first.
CREATE INDEX IF NOT EXISTS idx_notifications_recipient_visible
    ON notifications (recipient, visible_at DESC);

-- Email preferences per category: immediate, daily or off for each. What a
-- person chose before carries over: Mode Off is Off for every category, a
-- switch turned off is Off for its category, and Daily is Daily for every
-- category that was on. Account is always emailed and is not stored.
ALTER TABLE user_notification_prefs
    ADD COLUMN IF NOT EXISTS category_modes JSONB NOT NULL DEFAULT '{}'::jsonb;

UPDATE user_notification_prefs p
   SET category_modes = (
       SELECT jsonb_object_agg(c,
                CASE
                  WHEN p.mode = 'off' THEN 'off'
                  WHEN c = 'share' AND NOT p.shares_enabled THEN 'off'
                  WHEN c = 'comment' AND NOT p.comments_enabled THEN 'off'
                  WHEN c = 'mention' AND NOT p.mentions_enabled THEN 'off'
                  ELSE p.mode
                END)
         FROM unnest(ARRAY['share', 'comment', 'mention', 'approval', 'alert', 'script_run',
                           'connection_auth', 'review_queue', 'verification', 'channel']) AS c);

ALTER TABLE user_notification_prefs
    DROP COLUMN IF EXISTS mode,
    DROP COLUMN IF EXISTS shares_enabled,
    DROP COLUMN IF EXISTS comments_enabled,
    DROP COLUMN IF EXISTS mentions_enabled;
