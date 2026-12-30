-- 000429: attribute groups for epics and work items (#3711). A group is on the
-- epics or the work items of every project, or a Lead turns it on for one.
--
-- An epic and a work item are knowledge pages, and what the platform keeps of
-- them (state, assignee, due date) stays where the previous release reads and
-- writes it: under the item kind knowledge_page. The values of a group an
-- administrator defines are kept under the kinds epic and work_item, with the
-- page's id, so a group for knowledge pages is on no work item and a group for
-- work items is on no page. No row that is there now is changed.
ALTER TABLE attribute_groups ADD COLUMN IF NOT EXISTS every_epic BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE attribute_groups ADD COLUMN IF NOT EXISTS every_work_item BOOLEAN NOT NULL DEFAULT FALSE;

-- What the Leads of a project chose for its epics and work items. A project
-- with no row for a group and kind has what the nearest project above it chose,
-- and nothing when none did.
CREATE TABLE IF NOT EXISTS project_attribute_groups (
    project_id TEXT        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    group_id   TEXT        NOT NULL REFERENCES attribute_groups (id) ON DELETE CASCADE,
    item_kind  TEXT        NOT NULL CHECK (item_kind IN ('epic', 'work_item')),
    is_on      BOOLEAN     NOT NULL,
    set_by     TEXT        NOT NULL DEFAULT '',
    set_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (project_id, group_id, item_kind)
);
CREATE INDEX IF NOT EXISTS idx_project_attribute_groups_group ON project_attribute_groups (group_id);

-- A value outlives no epic or work item.
DROP TRIGGER IF EXISTS trg_portal_knowledge_pages_attributes_epic ON portal_knowledge_pages;
CREATE TRIGGER trg_portal_knowledge_pages_attributes_epic AFTER DELETE ON portal_knowledge_pages
    FOR EACH ROW WHEN (OLD.work_kind = 'epic') EXECUTE FUNCTION item_attributes_follow('epic', 'id');
DROP TRIGGER IF EXISTS trg_portal_knowledge_pages_attributes_work_item ON portal_knowledge_pages;
CREATE TRIGGER trg_portal_knowledge_pages_attributes_work_item AFTER DELETE ON portal_knowledge_pages
    FOR EACH ROW WHEN (OLD.work_kind = 'work_item') EXECUTE FUNCTION item_attributes_follow('work_item', 'id');
