-- One person's reaction to one comment (#3596), from a small fixed set the
-- server checks.
CREATE TABLE IF NOT EXISTS portal_thread_reactions (
    event_id   TEXT NOT NULL REFERENCES portal_thread_events(id) ON DELETE CASCADE,
    email      TEXT NOT NULL,
    reaction   TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (event_id, email, reaction)
);
