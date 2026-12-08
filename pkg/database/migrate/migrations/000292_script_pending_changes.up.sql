-- A change to a saved script the save gate refused (#2919), kept for its
-- author for a day. It never runs: saving it crosses every gate again.
CREATE TABLE IF NOT EXISTS script_pending_changes (
    script_id    UUID        NOT NULL REFERENCES scripts(id) ON DELETE CASCADE,
    author       TEXT        NOT NULL,
    base_version INTEGER     NOT NULL,
    source       TEXT        NOT NULL,
    described    TEXT        NOT NULL DEFAULT '',
    fields       JSONB       NOT NULL DEFAULT '{}',
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (script_id, author)
);

CREATE INDEX IF NOT EXISTS idx_script_pending_changes_updated ON script_pending_changes (updated_at);
