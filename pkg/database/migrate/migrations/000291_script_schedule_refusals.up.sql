-- A schedule that comes due and cannot run (#2936): one row per unbroken
-- stretch of refused fires, naming the one run recorded for it. A stretch is
-- open until a fire of the schedule produces a run. last_fire is the newest
-- fire counted, so two replicas that walked one fire count it once.
CREATE TABLE IF NOT EXISTS script_schedule_refusals (
    run_id      TEXT        PRIMARY KEY REFERENCES script_runs(id) ON DELETE CASCADE,
    schedule_id UUID        NOT NULL REFERENCES script_schedules(id) ON DELETE CASCADE,
    reason      TEXT        NOT NULL,
    fires       INTEGER     NOT NULL DEFAULT 1,
    first_fire  TIMESTAMPTZ NOT NULL,
    last_fire   TIMESTAMPTZ NOT NULL,
    ended_at    TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_script_schedule_refusals_open
    ON script_schedule_refusals (schedule_id) WHERE ended_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_script_schedule_refusals_schedule
    ON script_schedule_refusals (schedule_id);
