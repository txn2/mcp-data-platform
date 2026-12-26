-- Who last saved each thing of an application that a page edits, and the version
-- it left: a save that began from an earlier version names them (#3369, #3376).
CREATE TABLE IF NOT EXISTS application_changes (
    application_id TEXT NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    subject        TEXT NOT NULL,
    version        TEXT NOT NULL,
    changed_by     TEXT NOT NULL,
    changed_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (application_id, subject)
);
