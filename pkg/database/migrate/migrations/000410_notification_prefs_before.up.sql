-- What a person's email choices were before the page behind an email's
-- unsubscribe link changed them, so its "Turn them on again" can bring them
-- back (#3533). NULL is a person who never changed any there.
ALTER TABLE user_notification_prefs
    ADD COLUMN IF NOT EXISTS modes_before JSONB;
