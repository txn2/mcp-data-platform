-- 000341: work items have four states and an archive (#3575).
--
-- Doing goes: every item in it becomes To Do, ahead of the To Do items already
-- there and in the order it had. set_at stays, no history row is written and
-- nobody is told. A replica still on v1.196.x may write ato_work_doing during
-- the upgrade; the code reads that value as To Do.
--
-- Archived is a mark on the item, not a state: who archived it and when. The
-- state it had is kept, and archived_closed says whether that was Closed, so
-- an epic counts its archived closed items from this table alone.
ALTER TABLE project_work ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ;
ALTER TABLE project_work ADD COLUMN IF NOT EXISTS archived_by TEXT NOT NULL DEFAULT '';
ALTER TABLE project_work ADD COLUMN IF NOT EXISTS archived_closed BOOLEAN NOT NULL DEFAULT FALSE;
CREATE INDEX IF NOT EXISTS idx_project_work_live ON project_work (project_id, kind) WHERE archived_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_project_work_live_epic ON project_work (epic_id) WHERE archived_at IS NULL AND epic_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_project_work_archived ON project_work (project_id, archived_at DESC) WHERE archived_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_project_work_archived_closed ON project_work (epic_id) WHERE archived_closed;

WITH first_todo AS (
    SELECT w.project_id, MIN(w.rank) AS rank
      FROM project_work w
      JOIN item_attribute_values v ON v.item_kind = 'knowledge_page' AND v.item_id = w.page_id
       AND v.attribute_id = 'atr_work_state' AND v.text_value = 'ato_work_todo'
     WHERE w.kind = 'work_item'
     GROUP BY w.project_id
), doing AS (
    SELECT w.page_id, w.project_id,
           ROW_NUMBER() OVER (PARTITION BY w.project_id ORDER BY w.rank DESC, w.number DESC) AS back
      FROM project_work w
      JOIN item_attribute_values v ON v.item_kind = 'knowledge_page' AND v.item_id = w.page_id
       AND v.attribute_id = 'atr_work_state' AND v.text_value = 'ato_work_doing'
     WHERE w.kind = 'work_item'
)
UPDATE project_work w SET rank = f.rank - d.back
  FROM doing d
  JOIN first_todo f ON f.project_id = d.project_id
 WHERE w.page_id = d.page_id;

UPDATE item_attribute_values SET text_value = 'ato_work_todo', match_text = 'ato_work_todo'
 WHERE attribute_id = 'atr_work_state' AND text_value = 'ato_work_doing';

UPDATE attribute_options SET label = 'To Do' WHERE id = 'ato_work_todo';
DELETE FROM attribute_options WHERE id = 'ato_work_doing';
