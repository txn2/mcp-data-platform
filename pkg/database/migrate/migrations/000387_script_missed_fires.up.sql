-- Planned runs that did not start, by the hour they were noticed (#3401): the
-- schedule only kept their sum, so no page could say how many there were in a
-- time. A trigger writes them, so every running release counts alike.
CREATE TABLE IF NOT EXISTS script_missed_fires (
    schedule_id UUID NOT NULL REFERENCES script_schedules (id) ON DELETE CASCADE,
    hour        TIMESTAMPTZ NOT NULL,
    fires       BIGINT NOT NULL,
    PRIMARY KEY (schedule_id, hour)
);
CREATE INDEX IF NOT EXISTS idx_script_missed_fires_hour ON script_missed_fires (hour);

CREATE OR REPLACE FUNCTION keep_missed_fires() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO script_missed_fires (schedule_id, hour, fires)
    VALUES (NEW.id, date_trunc('hour', NOW()), NEW.missed_fires - OLD.missed_fires)
    ON CONFLICT (schedule_id, hour) DO UPDATE SET fires = script_missed_fires.fires + EXCLUDED.fires;
    -- As long as runs are kept at the most.
    DELETE FROM script_missed_fires WHERE schedule_id = NEW.id AND hour < NOW() - INTERVAL '400 days';
    RETURN NULL;
END $$;

DROP TRIGGER IF EXISTS keep_missed_fires ON script_schedules;
CREATE TRIGGER keep_missed_fires AFTER UPDATE OF missed_fires ON script_schedules
    FOR EACH ROW WHEN (NEW.missed_fires > OLD.missed_fires) EXECUTE FUNCTION keep_missed_fires();
