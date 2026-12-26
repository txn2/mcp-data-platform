-- The older release knows no request for a site.
DELETE FROM access_requests WHERE target_type = 'site';

ALTER TABLE access_requests DROP CONSTRAINT IF EXISTS access_requests_target_type_check;
ALTER TABLE access_requests ADD CONSTRAINT access_requests_target_type_check
    CHECK (target_type IN ('asset', 'collection', 'prompt', 'resource', 'portal', 'section'));

ALTER TABLE access_requests DROP COLUMN IF EXISTS environment;
