-- A failed message can be sent again (#3440): when it was, and with which
-- others, so that it gets its days to be sent anew and the page can say what
-- came of it. subject is what a list is searched for, and sent_to the address
-- the email went to when that is not the one the message names.
ALTER TABLE notifications ADD COLUMN IF NOT EXISTS subject TEXT NOT NULL DEFAULT '';
ALTER TABLE notifications ADD COLUMN IF NOT EXISTS sent_to TEXT NOT NULL DEFAULT '';
ALTER TABLE notifications ADD COLUMN IF NOT EXISTS resent_at TIMESTAMPTZ;
ALTER TABLE notifications ADD COLUMN IF NOT EXISTS resent_batch TEXT;
CREATE INDEX IF NOT EXISTS idx_notifications_resent_batch ON notifications(resent_batch) WHERE resent_batch IS NOT NULL;
