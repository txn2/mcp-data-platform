UPDATE attribute_groups SET description = 'What a work item holds: its state, assignee and due date'
 WHERE id = 'agr_project_work_item' AND description = 'What a work item holds: its state, assignee, start date and due date';
UPDATE attribute_groups SET description = 'What an epic holds: its status, owner and due date'
 WHERE id = 'agr_project_epic' AND description = 'What an epic holds: its status, owner, start date and due date';

DELETE FROM attributes WHERE id IN ('atr_work_start', 'atr_epic_start');

UPDATE attributes SET position = position - 1
 WHERE group_id IN ('agr_project_work_item', 'agr_project_epic') AND position > 2;
