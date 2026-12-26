-- What the older release cannot hold goes: requests for the portal or a
-- section, and requests that were taken back or ended without an answer.
DROP INDEX IF EXISTS access_requests_requester_idx;

DELETE FROM access_requests WHERE target_type IN ('portal', 'section') OR status IN ('withdrawn', 'expired');

ALTER TABLE access_requests DROP CONSTRAINT IF EXISTS access_requests_status_check;
ALTER TABLE access_requests ADD CONSTRAINT access_requests_status_check
    CHECK (status IN ('pending', 'approved', 'declined'));

ALTER TABLE access_requests DROP CONSTRAINT IF EXISTS access_requests_target_type_check;
ALTER TABLE access_requests ADD CONSTRAINT access_requests_target_type_check
    CHECK (target_type IN ('asset', 'collection', 'prompt', 'resource'));

ALTER TABLE access_requests DROP COLUMN IF EXISTS reason;
ALTER TABLE access_requests DROP COLUMN IF EXISTS wanted;
