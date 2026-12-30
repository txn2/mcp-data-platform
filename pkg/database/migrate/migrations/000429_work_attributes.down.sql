-- The release before has no epic or work item among the kinds of a group: the
-- values they hold are lost, and a group that applies to nothing else goes.
DROP TRIGGER IF EXISTS trg_portal_knowledge_pages_attributes_epic ON portal_knowledge_pages;
DROP TRIGGER IF EXISTS trg_portal_knowledge_pages_attributes_work_item ON portal_knowledge_pages;
DELETE FROM item_attribute_values WHERE item_kind IN ('epic', 'work_item');
DELETE FROM attribute_groups WHERE NOT builtin AND kinds <@ ARRAY['epic', 'work_item'];
UPDATE attribute_groups SET kinds = array_remove(array_remove(kinds, 'epic'), 'work_item') WHERE kinds && ARRAY['epic', 'work_item'];
DROP TABLE IF EXISTS project_attribute_groups;
ALTER TABLE attribute_groups DROP COLUMN IF EXISTS every_work_item;
ALTER TABLE attribute_groups DROP COLUMN IF EXISTS every_epic;
