-- When a person last changed a schedule. updated_at moves with every run it
-- starts, so it cannot say it. NULL for older schedules: nobody knows.
ALTER TABLE script_schedules ADD COLUMN IF NOT EXISTS changed_at TIMESTAMPTZ;

UPDATE script_schedules SET changed_at = updated_at WHERE changed_at IS NULL AND last_fire_at IS NULL AND missed_fires = 0;

CREATE OR REPLACE FUNCTION script_schedule_changed() RETURNS trigger AS $$
BEGIN
    IF TG_OP = 'INSERT' OR (NEW.cron_spec, NEW.timezone, NEW.params, NEW.enabled, NEW.environment, NEW.ends_on)
        IS DISTINCT FROM (OLD.cron_spec, OLD.timezone, OLD.params, OLD.enabled, OLD.environment, OLD.ends_on) THEN
        NEW.changed_at := NOW();
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS script_schedule_changed ON script_schedules;
CREATE TRIGGER script_schedule_changed BEFORE INSERT OR UPDATE ON script_schedules
    FOR EACH ROW EXECUTE FUNCTION script_schedule_changed();
