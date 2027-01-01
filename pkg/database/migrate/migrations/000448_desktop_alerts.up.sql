-- 000448: what the desktop app alerts a person to (#3752), and notifications
-- about work that is assigned to a person (#3756).

-- One row for each person who chose something; the others have none and get the
-- default of the installed release. kinds holds an answer for each type the person
-- was asked about, so a type that is added later starts as it does for everybody.
CREATE TABLE IF NOT EXISTS notification_desktop_alerts (
    email        TEXT PRIMARY KEY,
    kinds        JSONB NOT NULL DEFAULT '{}'::jsonb,
    quiet_on     BOOLEAN NOT NULL DEFAULT FALSE,
    quiet_from   TEXT NOT NULL DEFAULT '19:00',
    quiet_to     TEXT NOT NULL DEFAULT '07:30',
    quiet_zone   TEXT NOT NULL DEFAULT '',
    show_message BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Many work items that one call assigns to a person are one notification, which the
-- later ones of the call find by this.
CREATE INDEX IF NOT EXISTS idx_notifications_assigned_call
    ON notifications (recipient, (payload #>> '{assigned,call}'))
    WHERE category = 'assigned' AND payload #>> '{assigned,call}' IS NOT NULL;

-- A person who turned every kind of email off, or takes every kind in the daily
-- digest, chose that for kinds added later too. Everyone else is emailed at once
-- that work was assigned to them, as every category starts (000309, 000436).
UPDATE user_notification_prefs p
   SET category_modes = category_modes || jsonb_build_object('assigned', m.mode)
  FROM (VALUES ('off'), ('daily')) AS m(mode)
 WHERE NOT p.category_modes ? 'assigned'
   AND (SELECT COUNT(*) FROM jsonb_each_text(p.category_modes) e WHERE e.value = m.mode) >= 12
   AND NOT EXISTS (SELECT 1 FROM jsonb_each_text(p.category_modes) e WHERE e.value <> m.mode);
