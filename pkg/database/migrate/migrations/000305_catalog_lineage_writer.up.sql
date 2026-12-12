-- #3000: a project's "Used by this project's work" reads the tables each
-- linked automation's runs read from catalog_lineage by writer_kind and
-- writer_ref. No index covered them (the primary key leads with source_ref),
-- so every project open scanned the whole table, which grows with every
-- recorded query and run. Built concurrently so writes to the table are not
-- held for the build; the statement is alone in its file, outside any
-- transaction.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_catalog_lineage_writer ON catalog_lineage (writer_kind, writer_ref);
