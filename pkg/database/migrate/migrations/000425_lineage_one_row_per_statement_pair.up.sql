-- #3686: every SQL statement that wrote a table was a writer of its own, so an
-- edge had one row for each statement that ever wrote it, and a table that is
-- rebuilt often had thousands. The platform now keeps the latest statement of an
-- edge; this keeps that one of the rows there are.
DELETE FROM catalog_lineage l
USING (
    SELECT DISTINCT ON (source_ref, target_ref) source_ref, target_ref, writer_ref
    FROM catalog_lineage WHERE writer_kind = 'sql'
    ORDER BY source_ref, target_ref, written_at DESC, writer_ref DESC
) latest
WHERE l.writer_kind = 'sql' AND l.source_ref = latest.source_ref AND l.target_ref = latest.target_ref
  AND l.writer_ref <> latest.writer_ref;

-- What a walk is planned by would otherwise be the size from before.
ANALYZE catalog_lineage;
