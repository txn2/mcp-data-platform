UPDATE site_deployments SET action = 'publish' WHERE action = 'branch';
ALTER TABLE site_deployments DROP CONSTRAINT IF EXISTS site_deployments_action_check;
ALTER TABLE site_deployments ADD CONSTRAINT site_deployments_action_check
    CHECK (action IN ('publish', 'promote', 'rollback', 'application', 'offline', 'online', 'redirect', 'rename'));
DROP TABLE IF EXISTS site_branches;
