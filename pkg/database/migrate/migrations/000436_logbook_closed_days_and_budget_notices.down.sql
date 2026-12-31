-- The release before knows of no closed days and of no notices about budgets:
-- every day is open again, and what people were told of is forgotten.
DELETE FROM notifications WHERE category = 'budget';
UPDATE user_notification_prefs SET category_modes = category_modes - 'budget' WHERE category_modes ? 'budget';
DROP TRIGGER IF EXISTS trg_projects_budget_gone ON projects;
DROP TRIGGER IF EXISTS trg_projects_budget_moved ON projects;
DROP FUNCTION IF EXISTS project_budget_project_moved();
DROP TRIGGER IF EXISTS trg_project_work_budget_gone ON project_work;
DROP TRIGGER IF EXISTS trg_project_work_budget_moved ON project_work;
DROP FUNCTION IF EXISTS project_budget_work_moved();
DROP TRIGGER IF EXISTS trg_item_attribute_values_budget_gone ON item_attribute_values;
DROP TRIGGER IF EXISTS trg_item_attribute_values_budget_set ON item_attribute_values;
DROP FUNCTION IF EXISTS project_budget_value_changed();
DROP TRIGGER IF EXISTS trg_project_log_entries_budget ON project_log_entries;
DROP FUNCTION IF EXISTS project_budget_entry_changed();
DROP TABLE IF EXISTS project_budget_told;
DROP TABLE IF EXISTS project_budget_due;
DROP TABLE IF EXISTS project_budget_changes;
ALTER TABLE project_logs DROP COLUMN IF EXISTS tell;
DROP TRIGGER IF EXISTS trg_projects_log_closed ON projects;
DROP FUNCTION IF EXISTS project_log_closed_stays();
DELETE FROM project_events WHERE action IN ('log_closed', 'log_opened');
DROP TABLE IF EXISTS project_log_closed;
