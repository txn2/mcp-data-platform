-- Platform feedback improvements (#2885). A post is either a block (what the
-- agent was trying to do and what stopped it, #2820) or an improvement: what
-- was slow, repetitive or awkward, the change that would remove it, and what
-- that change would buy. A block keeps trying_to and blocked_by required; an
-- improvement keeps observed, proposal and benefit required, which the service
-- checks before anything is written.
ALTER TABLE platform_feedback ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'blocked';
ALTER TABLE platform_feedback DROP CONSTRAINT IF EXISTS platform_feedback_kind_check;
ALTER TABLE platform_feedback ADD CONSTRAINT platform_feedback_kind_check
    CHECK (kind IN ('blocked', 'improvement'));
ALTER TABLE platform_feedback ADD COLUMN IF NOT EXISTS observed     TEXT NOT NULL DEFAULT '';
ALTER TABLE platform_feedback ADD COLUMN IF NOT EXISTS proposal     TEXT NOT NULL DEFAULT '';
ALTER TABLE platform_feedback ADD COLUMN IF NOT EXISTS benefit      TEXT NOT NULL DEFAULT '';
ALTER TABLE platform_feedback ADD COLUMN IF NOT EXISTS benefit_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE platform_feedback DROP CONSTRAINT IF EXISTS platform_feedback_benefit_kind_check;
ALTER TABLE platform_feedback ADD CONSTRAINT platform_feedback_benefit_kind_check
    CHECK (benefit_kind IN ('', 'possible', 'fewer_steps', 'fewer_calls', 'fewer_tokens'));

-- What closing the loop says: the release a done (shipped) post went out in,
-- and why a declined one was declined. A repeat of a done or declined post is
-- refused with these, so an agent is told instead of posting it again.
ALTER TABLE platform_feedback ADD COLUMN IF NOT EXISTS status_release TEXT NOT NULL DEFAULT '';
ALTER TABLE platform_feedback ADD COLUMN IF NOT EXISTS status_reason  TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_platform_feedback_kind
    ON platform_feedback (kind, status, report_count DESC);

-- Which prompt to post platform feedback (or to capture knowledge) a tool
-- call's result carried, if any (#2885): refusal, missing, gate, or
-- pattern:<name>. A fixed label set by the platform, never caller text.
-- Admin > Platform feedback counts prompts shown per persona against the posts
-- that persona made, over a window the timestamp index bounds. No index of its
-- own: building one would scan every audit row under a lock at upgrade.
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS feedback_prompt TEXT;
