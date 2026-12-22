-- 000333 down: the releases this upgrade and add_environment made are kept,
-- recorded as releases, since removing one would stop the environment it
-- holds; the action they were recorded as is removed again.
UPDATE application_releases SET action = 'release' WHERE action = 'pin';
ALTER TABLE application_releases DROP CONSTRAINT IF EXISTS application_releases_action_check;
ALTER TABLE application_releases ADD CONSTRAINT application_releases_action_check
    CHECK (action IN ('release', 'rollback', 'import'));
