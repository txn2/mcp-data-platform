-- How a person arranged the Home of the portal (#3650): which widgets, where
-- they stand and what each shows. One row for each person who changed it; the
-- others have none and get the default of the installed release.
--
-- The version comes from a sequence, so that a version is never used twice, not
-- even after an arrangement was deleted and made again: a window that still
-- holds an older one is always refused.
CREATE SEQUENCE IF NOT EXISTS home_arrangements_version;

CREATE TABLE IF NOT EXISTS home_arrangements (
    owner      TEXT PRIMARY KEY,
    version    BIGINT NOT NULL DEFAULT nextval('home_arrangements_version'),
    widgets    JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER SEQUENCE home_arrangements_version OWNED BY home_arrangements.version;
