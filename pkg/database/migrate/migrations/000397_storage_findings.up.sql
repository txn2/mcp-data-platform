-- What the last listing found for one bucket and purpose (#3448): how many
-- files nothing uses and entries without their file, and the first of each.
CREATE TABLE IF NOT EXISTS storage_findings (
    bucket  TEXT NOT NULL,
    purpose TEXT NOT NULL,
    unused  BIGINT NOT NULL DEFAULT 0,
    missing BIGINT NOT NULL DEFAULT 0,
    unused_files  JSONB NOT NULL DEFAULT '[]',
    missing_files JSONB NOT NULL DEFAULT '[]',
    PRIMARY KEY (bucket, purpose)
);
