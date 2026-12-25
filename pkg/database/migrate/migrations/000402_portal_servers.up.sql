-- The servers that run the portal and when each last said so (#3474): the
-- editor of an application database says how many connections they open in all.
CREATE TABLE IF NOT EXISTS portal_servers (
    id      TEXT PRIMARY KEY,
    seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
