-- Who uploaded the schema a GraphQL connection uses (#3465): the page names
-- them, and it is empty for a schema that was read from the API or a catalog.
ALTER TABLE graphql_connection_schemas ADD COLUMN IF NOT EXISTS uploaded_by TEXT NOT NULL DEFAULT '';
-- How many events the segments of a window hold (#3494): a source is counted
-- without reading its files, also while a window is not packed yet.
ALTER TABLE webhook_windows ADD COLUMN IF NOT EXISTS raw_events BIGINT NOT NULL DEFAULT 0;
-- How many messages a re-read has to read, the day to go on from when it read
-- only the first of them, and that somebody asked it to stop (#3495).
ALTER TABLE webhook_imap_rereads ADD COLUMN IF NOT EXISTS total BIGINT NOT NULL DEFAULT 0;
ALTER TABLE webhook_imap_rereads ADD COLUMN IF NOT EXISTS continue_from DATE;
ALTER TABLE webhook_imap_rereads ADD COLUMN IF NOT EXISTS stop_asked BOOLEAN NOT NULL DEFAULT FALSE;
-- When the person with a mailbox's password was last reminded (#3495), so two
-- administrators do not write to them within the hour.
ALTER TABLE webhook_sources ADD COLUMN IF NOT EXISTS password_reminded_at TIMESTAMPTZ;
-- The last failure of a database listener, kept after it works again (#3496);
-- last_error says only whether it fails now.
ALTER TABLE webhook_pg_listeners ADD COLUMN IF NOT EXISTS last_failure TEXT NOT NULL DEFAULT '';
