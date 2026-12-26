-- The releases that ran here and since when (#3498), to choose from when a
-- post of Platform feedback is marked as shipped. Each start writes its own.
CREATE TABLE IF NOT EXISTS releases_run (
    version  TEXT PRIMARY KEY,
    first_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
