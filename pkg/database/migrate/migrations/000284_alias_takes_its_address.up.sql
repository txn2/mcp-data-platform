-- An alias takes what was addressed to it (#2894).
--
-- An alias is an address a person already receives things at: a colleague
-- shared with user@example.com, the person signs in as
-- user.lastname@example.com, and an administrator adds the first as their
-- alias. Records address a person by their own address, so what was sent to
-- the alias has to follow the person, and anything sent to it later has to be
-- stored under the person's address as well.
--
-- people_record_address is the address a record addressed to addr is stored
-- under: the person's own address when addr is one of their aliases, addr as
-- written otherwise.
CREATE OR REPLACE FUNCTION people_record_address(addr TEXT) RETURNS TEXT AS $$
    SELECT COALESCE((SELECT a.email FROM user_aliases a WHERE a.alias = lower(btrim(addr))), addr);
$$ LANGUAGE sql STABLE;

-- Every write of a share, a view share or a site grant to an address stores
-- it under its person. A trigger rather than each writer remembering to: the
-- writers that did not were how a share to an alias came to open nothing.
CREATE OR REPLACE FUNCTION people_record_share_address() RETURNS trigger AS $$
BEGIN
    IF NEW.shared_with_email IS NOT NULL AND NEW.shared_with_email <> '' THEN
        NEW.shared_with_email := people_record_address(NEW.shared_with_email);
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION people_record_grant_address() RETURNS trigger AS $$
BEGIN
    IF NEW.email <> '' THEN
        NEW.email := people_record_address(NEW.email);
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS portal_shares_record_address ON portal_shares;
CREATE TRIGGER portal_shares_record_address
    BEFORE INSERT OR UPDATE OF shared_with_email ON portal_shares
    FOR EACH ROW EXECUTE FUNCTION people_record_share_address();

DROP TRIGGER IF EXISTS portal_view_shares_record_address ON portal_view_shares;
CREATE TRIGGER portal_view_shares_record_address
    BEFORE INSERT OR UPDATE OF shared_with_email ON portal_view_shares
    FOR EACH ROW EXECUTE FUNCTION people_record_share_address();

DROP TRIGGER IF EXISTS site_grants_record_address ON site_grants;
CREATE TRIGGER site_grants_record_address
    BEFORE INSERT OR UPDATE OF email ON site_grants
    FOR EACH ROW EXECUTE FUNCTION people_record_grant_address();

-- people_move_address moves what is addressed to p_alias to the person at
-- p_person, as adding the alias does, and reports how much moved:
--   - active asset, collection, prompt, resource and folder shares, and view
--     shares, re-addressed;
--   - site grants re-addressed, merged with a grant the person already holds
--     on the same site: the stronger level, and every environment either
--     opened (none is all of them);
--   - a directory entry an administrator made for p_alias that never signed
--     in removed, with the personas assigned to it; the addresses it held
--     move to the person.
-- The caller has refused an address someone signed in with, and one that is
-- another person's.
CREATE OR REPLACE FUNCTION people_move_address(p_alias TEXT, p_person TEXT)
RETURNS TABLE (shares INT, view_shares INT, site_grants INT, addresses INT, directory_entry BOOLEAN) AS $$
DECLARE
    n_shares INT;
    n_views INT;
    n_grants INT;
    n_addresses INT;
    n_entry INT;
BEGIN
    UPDATE portal_shares SET shared_with_email = p_person
     WHERE lower(shared_with_email) = p_alias AND NOT revoked AND (expires_at IS NULL OR expires_at > NOW());
    GET DIAGNOSTICS n_shares = ROW_COUNT;

    UPDATE portal_view_shares SET shared_with_email = p_person
     WHERE lower(shared_with_email) = p_alias AND revoked_at IS NULL;
    GET DIAGNOSTICS n_views = ROW_COUNT;

    INSERT INTO site_grants AS g (site_id, email, persona, level, environments, granted_by, created_at)
    SELECT site_id, p_person, persona, level, environments, granted_by, created_at
      FROM site_grants WHERE email = p_alias
    ON CONFLICT (site_id, email, persona) DO UPDATE SET
        level = CASE WHEN g.level = 'manage' OR EXCLUDED.level = 'manage' THEN 'manage' ELSE 'view' END,
        environments = CASE
            WHEN cardinality(g.environments) = 0 OR cardinality(EXCLUDED.environments) = 0 THEN '{}'::TEXT[]
            ELSE ARRAY(SELECT DISTINCT e FROM unnest(g.environments || EXCLUDED.environments) AS e ORDER BY e)
        END;
    DELETE FROM site_grants WHERE email = p_alias;
    GET DIAGNOSTICS n_grants = ROW_COUNT;

    UPDATE user_aliases SET email = p_person WHERE email = p_alias AND alias <> p_person;
    GET DIAGNOSTICS n_addresses = ROW_COUNT;
    DELETE FROM user_aliases WHERE email = p_alias;
    DELETE FROM user_notification_prefs WHERE email = p_alias;
    DELETE FROM users WHERE email = p_alias AND last_seen_at IS NULL;
    GET DIAGNOSTICS n_entry = ROW_COUNT;

    RETURN QUERY SELECT n_shares, n_views, n_grants, n_addresses, n_entry > 0;
END;
$$ LANGUAGE plpgsql;

-- What was sent to an existing alias after it was added, through a writer
-- that did not store it under the person, follows the person now.
DO $$
DECLARE
    a RECORD;
BEGIN
    FOR a IN SELECT alias, email FROM user_aliases LOOP
        PERFORM people_move_address(a.alias, a.email);
    END LOOP;
END;
$$;
