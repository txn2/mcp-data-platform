ALTER TABLE project_work DROP COLUMN IF EXISTS changed_at;
ALTER TABLE project_relations DROP COLUMN IF EXISTS label_other;
ALTER TABLE projects DROP COLUMN IF EXISTS own_page_order;
