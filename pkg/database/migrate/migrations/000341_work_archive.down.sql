-- Archived items return to the column of the state they kept. The items that
-- were in Doing stay To Do: which they were is not recorded.
INSERT INTO attribute_options (id, attribute_id, key, label, position)
VALUES ('ato_work_doing', 'atr_work_state', 'doing', 'Doing', 2)
ON CONFLICT (id) DO NOTHING;
UPDATE attribute_options SET label = 'Todo' WHERE id = 'ato_work_todo';
DROP INDEX IF EXISTS idx_project_work_archived_closed;
DROP INDEX IF EXISTS idx_project_work_archived;
DROP INDEX IF EXISTS idx_project_work_live_epic;
DROP INDEX IF EXISTS idx_project_work_live;
ALTER TABLE project_work DROP COLUMN IF EXISTS archived_closed;
ALTER TABLE project_work DROP COLUMN IF EXISTS archived_by;
ALTER TABLE project_work DROP COLUMN IF EXISTS archived_at;
