-- A request for access says what was wanted, to look or to change, and why it
-- was declined; it can be for the portal or one of its sections, and its
-- sender can take it back (#3306, #3434). One that ended without an answer is
-- marked so when its sender asks again: while it was pending, it kept them from
-- asking.
ALTER TABLE access_requests ADD COLUMN IF NOT EXISTS wanted TEXT NOT NULL DEFAULT '';
ALTER TABLE access_requests ADD COLUMN IF NOT EXISTS reason TEXT NOT NULL DEFAULT '';

ALTER TABLE access_requests DROP CONSTRAINT IF EXISTS access_requests_target_type_check;
ALTER TABLE access_requests ADD CONSTRAINT access_requests_target_type_check
    CHECK (target_type IN ('asset', 'collection', 'prompt', 'resource', 'portal', 'section'));

ALTER TABLE access_requests DROP CONSTRAINT IF EXISTS access_requests_status_check;
ALTER TABLE access_requests ADD CONSTRAINT access_requests_status_check
    CHECK (status IN ('pending', 'approved', 'declined', 'withdrawn', 'expired'));

-- The last request of one person for one thing, which the refusing page reads.
CREATE INDEX IF NOT EXISTS access_requests_requester_idx
    ON access_requests (requester_id, target_type, target_id, created_at DESC);
