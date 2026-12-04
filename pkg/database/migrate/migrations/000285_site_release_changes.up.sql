-- #2895: each release keeps what it changed from the release before it, so
-- the releases list reads four columns instead of comparing two manifests per
-- row. NULL is a release with nothing to compare against: its own files, or
-- the previous release's, were removed by the release limit before this ran.
ALTER TABLE site_releases ADD COLUMN IF NOT EXISTS changes_added   INT;
ALTER TABLE site_releases ADD COLUMN IF NOT EXISTS changes_changed INT;
ALTER TABLE site_releases ADD COLUMN IF NOT EXISTS changes_removed INT;
ALTER TABLE site_releases ADD COLUMN IF NOT EXISTS bytes_change    BIGINT;

-- What a release serves: for each path, the row of the nearest release in its
-- manifest chain, unless that row removes the path (sitestore's treeOn).
CREATE OR REPLACE FUNCTION site_release_output(p_release TEXT)
RETURNS TABLE (f_path TEXT, f_sha256 TEXT, f_size BIGINT)
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE chain AS (
        SELECT id, manifest_parent, 0 AS depth FROM site_releases WHERE id = p_release
        UNION ALL
        SELECT r.id, r.manifest_parent, c.depth + 1
          FROM site_releases r JOIN chain c ON r.id = c.manifest_parent
    )
    SELECT n.path, n.sha256, n.size FROM (
        SELECT DISTINCT ON (f.path) f.path, f.sha256, f.size, f.removed
          FROM site_release_files f JOIN chain c ON f.release_id = c.id
         WHERE f.tree = 'output'
         ORDER BY f.path, c.depth
    ) n
    WHERE NOT n.removed
$$;

-- What a release changed from the one numbered before it: paths added, paths
-- whose digest differs, paths removed, and the change in the bytes served
-- (site.DiffFiles' rule). Release 1 is compared with nothing. No row when
-- either release's files are gone.
CREATE OR REPLACE FUNCTION site_release_changes(p_release TEXT)
RETURNS TABLE (added INT, changed INT, removed INT, bytes BIGINT)
LANGUAGE plpgsql STABLE AS $$
DECLARE
    v_site   TEXT;
    v_number INT;
    v_pruned BOOLEAN;
    v_prev   TEXT;
BEGIN
    SELECT site_id, number, pruned_at IS NOT NULL INTO v_site, v_number, v_pruned
      FROM site_releases WHERE id = p_release;
    IF NOT FOUND OR v_pruned THEN
        RETURN;
    END IF;
    IF v_number > 1 THEN
        SELECT id INTO v_prev FROM site_releases
         WHERE site_id = v_site AND number = v_number - 1 AND pruned_at IS NULL;
        IF v_prev IS NULL THEN
            RETURN;
        END IF;
    END IF;
    RETURN QUERY
        SELECT (count(*) FILTER (WHERE a.f_path IS NULL))::INT,
               (count(*) FILTER (WHERE a.f_path IS NOT NULL AND b.f_path IS NOT NULL AND a.f_sha256 <> b.f_sha256))::INT,
               (count(*) FILTER (WHERE b.f_path IS NULL))::INT,
               (COALESCE(sum(b.f_size), 0) - COALESCE(sum(a.f_size), 0))::BIGINT
          FROM (SELECT * FROM site_release_output(v_prev)) a
          FULL JOIN (SELECT * FROM site_release_output(p_release)) b ON a.f_path = b.f_path;
END
$$;

-- The releases written before this.
UPDATE site_releases r
   SET (changes_added, changes_changed, changes_removed, bytes_change) =
       (SELECT c.added, c.changed, c.removed, c.bytes FROM site_release_changes(r.id) c)
 WHERE r.changes_added IS NULL AND r.pruned_at IS NULL;
