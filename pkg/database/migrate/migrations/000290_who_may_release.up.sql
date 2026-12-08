-- 000290: who may release into an environment (#2938), one setting on a
-- site's and an application's environments: 'anyone' who manages it, agents
-- and scripts included, or 'people' only.
--
-- Nobody gains access. A site environment is 'people' unless an administrator
-- had marked it agents_may_promote; dev takes every publish and is 'anyone'.
-- requires_approval stays on the site environments that have it, which keep
-- sending their promotions to Approvals. An application environment that
-- required approval is 'people', and runs only what its release holds
-- (released_only), which that setting also meant.
--
-- site_environments.agents_may_promote and
-- application_environments.requires_approval are no longer read. They stay so
-- that a replica still running the previous version keeps working while the
-- deployment rolls.
ALTER TABLE site_environments ADD COLUMN IF NOT EXISTS who_may_release TEXT NOT NULL DEFAULT 'people';
ALTER TABLE site_environments DROP CONSTRAINT IF EXISTS site_environments_who_may_release;
ALTER TABLE site_environments ADD CONSTRAINT site_environments_who_may_release CHECK (who_may_release IN ('anyone', 'people'));
UPDATE site_environments SET who_may_release = 'anyone' WHERE agents_may_promote OR name = 'dev';

ALTER TABLE application_environments ADD COLUMN IF NOT EXISTS who_may_release TEXT NOT NULL DEFAULT 'anyone';
ALTER TABLE application_environments DROP CONSTRAINT IF EXISTS application_environments_who_may_release;
ALTER TABLE application_environments ADD CONSTRAINT application_environments_who_may_release CHECK (who_may_release IN ('anyone', 'people'));
ALTER TABLE application_environments ADD COLUMN IF NOT EXISTS released_only BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE application_environments SET who_may_release = 'people', released_only = TRUE WHERE requires_approval;
