DROP TRIGGER IF EXISTS keep_missed_fires ON script_schedules;
DROP FUNCTION IF EXISTS keep_missed_fires();
DROP TABLE IF EXISTS script_missed_fires;
