DROP TRIGGER IF EXISTS trg_portal_shares_from_link ON portal_shares;
DROP TRIGGER IF EXISTS trg_portal_shares_with_link ON portal_shares;
DROP FUNCTION IF EXISTS portal_share_from_link();
DROP FUNCTION IF EXISTS portal_share_with_link();
DROP INDEX IF EXISTS idx_portal_shares_from_link;
DROP TRIGGER IF EXISTS trg_portal_shares_ended ON portal_shares;
DROP FUNCTION IF EXISTS portal_share_ended();
ALTER TABLE portal_shares
    DROP COLUMN IF EXISTS from_link,
    DROP COLUMN IF EXISTS revoked_by,
    DROP COLUMN IF EXISTS revoked_at;
