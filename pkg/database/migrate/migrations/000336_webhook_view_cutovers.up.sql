-- 000336: the cutover each webhook source's view was last written with (#3241).
--
-- A source's view reads windows that start before before_start from the
-- compacted table, the rest and the windows raw_windows names from the raw
-- segments. The compactor writes the view while it holds this row, and stores
-- the cutover once the view holds it; raw retention reads the row, and releases
-- a window's raw segments only when the view no longer reads them.
CREATE TABLE IF NOT EXISTS webhook_view_cutovers (
    source       TEXT          PRIMARY KEY REFERENCES webhook_sources(name) ON DELETE CASCADE,
    before_start TIMESTAMPTZ   NOT NULL DEFAULT '0001-01-01 00:00:00+00',
    raw_windows  TIMESTAMPTZ[] NOT NULL DEFAULT '{}',
    written_at   TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);
