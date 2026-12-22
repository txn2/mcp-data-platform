UPDATE script_draft_runs SET status = 'failed' WHERE status = 'canceled';
ALTER TABLE script_draft_runs DROP CONSTRAINT IF EXISTS script_draft_runs_status_check;
ALTER TABLE script_draft_runs ADD CONSTRAINT script_draft_runs_status_check
    CHECK (status IN ('running', 'succeeded', 'failed'));
