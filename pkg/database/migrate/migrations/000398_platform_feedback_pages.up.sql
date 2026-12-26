-- The pages of Platform feedback (#3498 to #3501): the task made from a post,
-- and indexes for what each post's sends became and for how often agents were
-- asked. As in 000312, ON ONLY takes no time here: the audit store builds each
-- partition's index concurrently (pkg/audit/postgres/connectionindex.go).
ALTER TABLE platform_feedback ADD COLUMN IF NOT EXISTS task_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_notifications_platform_feedback
    ON notifications (split_part(payload -> 'document' ->> 'key', ':', 2))
    WHERE payload -> 'document' ->> 'key' LIKE 'platform_feedback:%';
CREATE INDEX IF NOT EXISTS idx_audit_logs_feedback_prompt
    ON ONLY audit_logs (timestamp, persona, feedback_prompt) WHERE feedback_prompt IS NOT NULL;
