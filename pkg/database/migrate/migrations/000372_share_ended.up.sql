-- Who ended a share, and when, for the person it was with (#3351). The time is
-- set by the database, so a share ended through any door carries it.
ALTER TABLE portal_shares
    ADD COLUMN IF NOT EXISTS revoked_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS revoked_by TEXT NOT NULL DEFAULT '';

CREATE OR REPLACE FUNCTION portal_share_ended() RETURNS TRIGGER AS $$
BEGIN
    NEW.revoked_at := NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_portal_shares_ended ON portal_shares;
CREATE TRIGGER trg_portal_shares_ended BEFORE UPDATE OF revoked ON portal_shares
    FOR EACH ROW WHEN (NEW.revoked AND NOT OLD.revoked) EXECUTE FUNCTION portal_share_ended();

-- The link a person's own share came from when they signed in on it. Such a
-- share ends when the link does, by its date or because somebody ended it. The
-- ones made before do not say which link they came from, and stay as they are.
ALTER TABLE portal_shares ADD COLUMN IF NOT EXISTS from_link TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_portal_shares_from_link ON portal_shares (from_link) WHERE from_link <> '';

CREATE OR REPLACE FUNCTION portal_share_from_link() RETURNS TRIGGER AS $$
BEGIN
    SELECT l.expires_at, l.revoked INTO NEW.expires_at, NEW.revoked
      FROM portal_shares l WHERE l.id = NEW.from_link FOR SHARE;
    NEW.revoked := COALESCE(NEW.revoked, TRUE);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION portal_share_with_link() RETURNS TRIGGER AS $$
BEGIN
    UPDATE portal_shares
       SET expires_at = NEW.expires_at,
           revoked = revoked OR NEW.revoked,
           revoked_by = CASE WHEN NEW.revoked AND NOT revoked THEN NEW.revoked_by ELSE revoked_by END
     WHERE from_link = NEW.id;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_portal_shares_from_link ON portal_shares;
CREATE TRIGGER trg_portal_shares_from_link BEFORE INSERT ON portal_shares
    FOR EACH ROW WHEN (NEW.from_link <> '') EXECUTE FUNCTION portal_share_from_link();
DROP TRIGGER IF EXISTS trg_portal_shares_with_link ON portal_shares;
CREATE TRIGGER trg_portal_shares_with_link AFTER UPDATE OF revoked, expires_at ON portal_shares
    FOR EACH ROW WHEN (NEW.from_link = '' AND (NEW.revoked <> OLD.revoked OR NEW.expires_at IS DISTINCT FROM OLD.expires_at))
    EXECUTE FUNCTION portal_share_with_link();
