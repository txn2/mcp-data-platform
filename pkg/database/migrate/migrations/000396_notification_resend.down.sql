DROP INDEX IF EXISTS idx_notifications_resent_batch;
ALTER TABLE notifications DROP COLUMN IF EXISTS resent_batch;
ALTER TABLE notifications DROP COLUMN IF EXISTS resent_at;
ALTER TABLE notifications DROP COLUMN IF EXISTS sent_to;
ALTER TABLE notifications DROP COLUMN IF EXISTS subject;
