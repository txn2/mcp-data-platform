-- A deleted project's name and who deleted it, for the people who could open
-- it: its address tells them that it was deleted, and anyone else nothing (#3316).
CREATE TABLE IF NOT EXISTS deleted_projects (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    people     TEXT[] NOT NULL DEFAULT '{}',
    personas   TEXT[] NOT NULL DEFAULT '{}',
    deleted_by TEXT NOT NULL,
    deleted_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
