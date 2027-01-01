-- The day work on an epic or a work item starts (#3591): a value of a built-in
-- attribute beside the due date, locked as every attribute of these groups is.
-- Nothing is filled in: an item from before has a due date alone, or neither.
UPDATE attributes SET position = position + 1
 WHERE group_id IN ('agr_project_work_item', 'agr_project_epic') AND position >= 2
   AND NOT EXISTS (SELECT 1 FROM attributes WHERE id = 'atr_work_start');

INSERT INTO attributes (id, group_id, key, label, type, position, show_in_lists, created_by) VALUES
    ('atr_work_start', 'agr_project_work_item', 'start', 'Start date', 'date', 2, TRUE, 'system'),
    ('atr_epic_start', 'agr_project_epic', 'start', 'Start date', 'date', 2, TRUE, 'system')
ON CONFLICT (id) DO NOTHING;

UPDATE attribute_groups SET description = 'What a work item holds: its state, assignee, start date and due date'
 WHERE id = 'agr_project_work_item' AND description = 'What a work item holds: its state, assignee and due date';
UPDATE attribute_groups SET description = 'What an epic holds: its status, owner, start date and due date'
 WHERE id = 'agr_project_epic' AND description = 'What an epic holds: its status, owner and due date';
