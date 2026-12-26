ALTER TABLE webhook_pg_listeners DROP COLUMN IF EXISTS last_failure;
ALTER TABLE webhook_sources DROP COLUMN IF EXISTS password_reminded_at;
ALTER TABLE webhook_imap_rereads DROP COLUMN IF EXISTS stop_asked;
ALTER TABLE webhook_imap_rereads DROP COLUMN IF EXISTS continue_from;
ALTER TABLE webhook_imap_rereads DROP COLUMN IF EXISTS total;
ALTER TABLE webhook_windows DROP COLUMN IF EXISTS raw_events;
ALTER TABLE graphql_connection_schemas DROP COLUMN IF EXISTS uploaded_by;
