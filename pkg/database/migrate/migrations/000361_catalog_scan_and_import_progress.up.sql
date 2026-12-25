-- Scans of single connections (#3454). A row is a connection that is to be
-- scanned or is being scanned: a request for one, or one of the scan of all.
-- It goes when the connection's outcome is recorded.
CREATE TABLE IF NOT EXISTS catalog_scan_work (
    connection_kind TEXT        NOT NULL,
    connection_name TEXT        NOT NULL,
    everything      BOOLEAN     NOT NULL DEFAULT FALSE,
    requested_by    TEXT        NOT NULL DEFAULT '',
    requested_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at      TIMESTAMPTZ,
    PRIMARY KEY (connection_kind, connection_name)
);
ALTER TABLE catalog_scan_state ADD COLUMN IF NOT EXISTS finished_at TIMESTAMPTZ;

-- Where a schema document comes from, and since when the scans of its
-- connection no longer find it (#3455).
ALTER TABLE catalog_documents
    ADD COLUMN IF NOT EXISTS made_from     TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS api_catalog   TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS missing_since TIMESTAMPTZ;

-- How far an import is, a request to stop it, and whether it was stopped or
-- interrupted (#3456). The error column says so too, for the release before.
ALTER TABLE catalog_imports
    ADD COLUMN IF NOT EXISTS outcome           TEXT  NOT NULL DEFAULT '' CHECK (outcome IN ('', 'stopped', 'interrupted')),
    ADD COLUMN IF NOT EXISTS progress          JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS stop_requested_by TEXT,
    ADD COLUMN IF NOT EXISTS stop_requested_at TIMESTAMPTZ;

-- Everything an import did not carry over; its report keeps the first 500.
-- kind and name are what an administrator reads in place of the URN.
CREATE TABLE IF NOT EXISTS catalog_import_skips (
    import_id UUID    NOT NULL REFERENCES catalog_imports (id) ON DELETE CASCADE,
    position  INTEGER NOT NULL,
    urn       TEXT    NOT NULL,
    code      TEXT    NOT NULL,
    reason    TEXT    NOT NULL,
    found_in  TEXT    NOT NULL DEFAULT '',
    kind      TEXT    NOT NULL GENERATED ALWAYS AS (split_part(urn, ':', 3)) STORED,
    name      TEXT    NOT NULL GENERATED ALWAYS AS (CASE
        WHEN urn LIKE 'urn:li:dataset:(%' THEN split_part(urn, ',', 2)
        WHEN urn LIKE 'urn:li:schemaField:(%' THEN split_part(urn, ',', 2) || '.' || rtrim(split_part(urn, ',', 4), ')')
        WHEN urn LIKE 'urn:li:%:%' THEN substr(urn, length('urn:li:' || split_part(urn, ':', 3) || ':') + 1)
        ELSE urn END) STORED,
    PRIMARY KEY (import_id, position)
);
INSERT INTO catalog_import_skips (import_id, position, urn, code, reason, found_in)
SELECT i.id, s.position, COALESCE(s.item->>'urn', ''),
    CASE WHEN s.item->>'reason' LIKE 'no connection''s catalog holds%' THEN 'not_cataloged'
         WHEN s.item->>'reason' LIKE 'its platform is not%' THEN 'not_scanned'
         WHEN s.item->>'reason' LIKE 'Tableau entities%' THEN 'tableau'
         WHEN s.item->>'reason' LIKE 'the import has no catalog entity%' THEN 'not_imported'
         WHEN s.item->>'reason' LIKE 'this kind of DataHub entity%' THEN 'unsupported'
         WHEN s.item->>'reason' LIKE 'written in the platform catalog%' THEN 'kept'
         WHEN s.item->>'reason' LIKE 'the catalog dataset has no column%' THEN 'no_column'
         WHEN s.item->>'reason' LIKE 'DataHub could not read it%' THEN 'unreadable'
         ELSE 'invalid' END,
    COALESCE(s.item->>'reason', ''), COALESCE(s.item->>'where', '')
FROM catalog_imports i
CROSS JOIN LATERAL jsonb_array_elements(COALESCE(NULLIF(i.report->'skipped', 'null'::jsonb), '[]'::jsonb)) WITH ORDINALITY AS s(item, position)
ON CONFLICT DO NOTHING;
