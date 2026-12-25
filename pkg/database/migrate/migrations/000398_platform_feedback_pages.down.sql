DROP INDEX IF EXISTS idx_audit_logs_feedback_prompt;
DROP INDEX IF EXISTS idx_notifications_platform_feedback;
ALTER TABLE platform_feedback DROP COLUMN IF EXISTS task_id;
