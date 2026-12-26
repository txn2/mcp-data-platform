-- What a change replaced, kept for the few minutes in which the person who
-- made it can take it back (#3584). before holds what the kind's own restore
-- reads, never a secret.
CREATE TABLE IF NOT EXISTS undo_steps (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    subject    TEXT NOT NULL,
    made_by    TEXT NOT NULL,
    before     JSONB NOT NULL,
    made_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_undo_steps_expires_at ON undo_steps (expires_at);
