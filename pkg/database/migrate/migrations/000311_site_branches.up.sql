-- 000311: branches of a site (#2893).
--
-- A branch is an ordinary site started from another one, its original, with
-- the release it started from. It is open until it is released into the
-- original or closed; from then on it takes no release. A site has at most
-- one original. Deleting the original removes the row, which leaves the
-- branch an ordinary site, and deleting the branch removes it from the
-- original's list.
CREATE TABLE IF NOT EXISTS site_branches (
    site_id          TEXT PRIMARY KEY REFERENCES sites(id) ON DELETE CASCADE,
    original_id      TEXT NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    started_from     TEXT NOT NULL CHECK (started_from IN ('prod', 'dev', 'empty')),
    -- The original's release the branch is compared from: the one whose files
    -- it started with, or for an empty branch the one the original served
    -- people then. 0 when the original had no release.
    start_release    INTEGER NOT NULL DEFAULT 0,
    status           TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'released', 'closed')),
    -- The branch's release that was released, and the original's it became.
    released         INTEGER NOT NULL DEFAULT 0,
    original_release INTEGER NOT NULL DEFAULT 0,
    -- Pages of the original a person chose to leave without a redirect.
    left_gone        TEXT[] NOT NULL DEFAULT '{}',
    created_by       TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ended_by         TEXT NOT NULL DEFAULT '',
    ended_at         TIMESTAMPTZ,
    CHECK (site_id <> original_id),
    CHECK ((status = 'open') = (ended_at IS NULL))
);
CREATE INDEX IF NOT EXISTS idx_site_branches_original ON site_branches (original_id, created_at DESC);

-- A release of a branch into its original moves the original's dev: a move of
-- its own, with the branch and its release in detail.
ALTER TABLE site_deployments DROP CONSTRAINT IF EXISTS site_deployments_action_check;
ALTER TABLE site_deployments ADD CONSTRAINT site_deployments_action_check
    CHECK (action IN ('publish', 'promote', 'rollback', 'application', 'offline', 'online', 'redirect', 'rename', 'branch'));
