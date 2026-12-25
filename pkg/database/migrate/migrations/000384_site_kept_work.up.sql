-- What a copy found stays until somebody has seen it (#3379): the pages with a form, the addresses left when the limit was reached.
ALTER TABLE site_jobs ADD COLUMN IF NOT EXISTS forms JSONB NOT NULL DEFAULT '[]';
ALTER TABLE site_jobs ADD COLUMN IF NOT EXISTS left_over INT NOT NULL DEFAULT 0;
ALTER TABLE site_jobs ADD COLUMN IF NOT EXISTS seen_at TIMESTAMPTZ;
-- Nobody is told of the results from before this release.
UPDATE site_jobs SET seen_at = updated_at WHERE status <> 'running' AND seen_at IS NULL;
-- Checking a list of addresses (#3386) and taking a picture of a page (#3385) report their step the same way. They belong to the person who started them; the result is kept for a day.
ALTER TABLE site_jobs ADD COLUMN IF NOT EXISTS result JSONB;
ALTER TABLE site_jobs DROP CONSTRAINT IF EXISTS site_jobs_kind_check;
ALTER TABLE site_jobs ADD CONSTRAINT site_jobs_kind_check CHECK (kind IN ('publish', 'crawl', 'check', 'capture'));
-- Where the missing pages of a branch lead, chosen one by one and published when the branch is released (#3394).
ALTER TABLE site_branches ADD COLUMN IF NOT EXISTS redirects JSONB NOT NULL DEFAULT '{}';
-- The next two name stored objects, so their rows outlive a deleted site until the daily cleanup has removed the objects.
-- The files of an upload that arrived already (#3383), so an upload that was cut off sends only the rest. arrived is set once the content is stored.
CREATE TABLE IF NOT EXISTS site_upload_files (
    site_id    TEXT        NOT NULL,
    sha256     TEXT        NOT NULL,
    size       BIGINT      NOT NULL,
    arrived    BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (site_id, sha256)
);
-- The pictures a person took of a site's pages (#3385), kept for 7 days and shown to that person only.
CREATE TABLE IF NOT EXISTS site_captures (
    id          TEXT        NOT NULL PRIMARY KEY,
    site_id     TEXT        NOT NULL,
    environment TEXT        NOT NULL,
    created_by  TEXT        NOT NULL,
    page        TEXT        NOT NULL,
    report      JSONB       NOT NULL,
    pictures    JSONB       NOT NULL,
    deleted_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_site_captures_person ON site_captures (site_id, created_by, created_at DESC);
