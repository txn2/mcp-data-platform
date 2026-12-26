DROP TRIGGER IF EXISTS script_schedule_changed ON script_schedules;
DROP FUNCTION IF EXISTS script_schedule_changed();
ALTER TABLE script_schedules DROP COLUMN IF EXISTS changed_at;
