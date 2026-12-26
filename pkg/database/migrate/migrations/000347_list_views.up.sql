-- A search, filters, an order and columns that a person keeps under a name for
-- one list of the portal (#3584). Only that person reads it.
CREATE TABLE IF NOT EXISTS list_views (
    id         TEXT PRIMARY KEY,
    owner      TEXT NOT NULL,
    list       TEXT NOT NULL,
    name       TEXT NOT NULL,
    look       JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_list_views_owner ON list_views (owner, list, lower(name));
