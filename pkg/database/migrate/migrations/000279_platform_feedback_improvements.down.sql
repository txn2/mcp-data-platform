ALTER TABLE audit_logs DROP COLUMN IF EXISTS feedback_prompt;
DROP INDEX IF EXISTS idx_platform_feedback_kind;
ALTER TABLE platform_feedback DROP CONSTRAINT IF EXISTS platform_feedback_benefit_kind_check;
ALTER TABLE platform_feedback DROP CONSTRAINT IF EXISTS platform_feedback_kind_check;
ALTER TABLE platform_feedback
    DROP COLUMN IF EXISTS kind,
    DROP COLUMN IF EXISTS observed,
    DROP COLUMN IF EXISTS proposal,
    DROP COLUMN IF EXISTS benefit,
    DROP COLUMN IF EXISTS benefit_kind,
    DROP COLUMN IF EXISTS status_release,
    DROP COLUMN IF EXISTS status_reason;
