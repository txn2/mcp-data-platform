-- The order a person set for a project's own pages, what a relation is called
-- from its other side, and when an epic or a work item last changed (#3584).
ALTER TABLE projects ADD COLUMN IF NOT EXISTS own_page_order TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE project_relations ADD COLUMN IF NOT EXISTS label_other TEXT NOT NULL DEFAULT '';
ALTER TABLE project_work ADD COLUMN IF NOT EXISTS changed_at TIMESTAMPTZ;
