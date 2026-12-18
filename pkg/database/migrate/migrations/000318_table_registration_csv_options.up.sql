-- How a registration reads a CSV (#3146, #3147). Every follow rewrites the
-- table statement from the record, so the choices a registration was made
-- with are kept on it:
--
-- headerless: the file's first line is a row, not its header, and the table
-- statement skips no line.
-- columns_given: the columns are the names (and types) the caller gave, kept
-- across versions, rather than the ones each version's header declares.
-- converted_key: the Parquet file a large, gzipped or typed CSV was converted
-- to, which the table reads. It is removed with the registration and replaced
-- by each follow; empty for a table over the file itself.
-- row_count: the rows the last conversion wrote.
-- conversion_*: where a conversion that runs apart from its request stands:
-- its state (converting, failed, or empty when done), the bytes of the stored
-- file read of its total, why it failed, when it last reported (one silent
-- for minutes stopped with its replica), and the token of the conversion the
-- record waits on, so a later one takes the place of an earlier one.
ALTER TABLE table_registrations
    ADD COLUMN IF NOT EXISTS headerless BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS columns_given BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS converted_key TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS row_count BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS conversion_state TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS conversion_read_bytes BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS conversion_total_bytes BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS conversion_error TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS conversion_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS conversion_token TEXT NOT NULL DEFAULT '';
