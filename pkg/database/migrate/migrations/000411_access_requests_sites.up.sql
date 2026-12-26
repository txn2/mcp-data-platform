-- A request for access can be for a site, asked for on the page of the site
-- that refuses somebody (#3535), and names the environment they wanted.
ALTER TABLE access_requests ADD COLUMN IF NOT EXISTS environment TEXT NOT NULL DEFAULT '';

ALTER TABLE access_requests DROP CONSTRAINT IF EXISTS access_requests_target_type_check;
ALTER TABLE access_requests ADD CONSTRAINT access_requests_target_type_check
    CHECK (target_type IN ('asset', 'collection', 'prompt', 'resource', 'portal', 'section', 'site'));
