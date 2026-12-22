-- 000337: a background draft its owner canceled (#3246).
--
-- cancel_run marks a person's own running background draft canceled, and the
-- replica running it stops it at its next report. 000195 admitted only
-- running, succeeded and failed, so the mark was refused and the draft ran on.
-- The previous release never writes canceled, so it reads every row as
-- before.
ALTER TABLE script_draft_runs DROP CONSTRAINT IF EXISTS script_draft_runs_status_check;
ALTER TABLE script_draft_runs ADD CONSTRAINT script_draft_runs_status_check
    CHECK (status IN ('running', 'succeeded', 'failed', 'canceled'));
