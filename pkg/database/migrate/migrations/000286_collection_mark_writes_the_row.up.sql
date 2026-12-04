-- A member write marks its collection due by writing the collection row, even
-- when the collection is due already (#2900). The tile worker's clear judges a
-- collection's members from its statement snapshot and leaves a row whose
-- version it did not see; a mark that wrote nothing on a due collection left
-- no trace of the write, and a clear racing it could take the collection out
-- of the due set with the new members unseen.
CREATE OR REPLACE FUNCTION thumbnail_mark_collections_due(ids TEXT[]) RETURNS void
    LANGUAGE plpgsql AS $$
BEGIN
    UPDATE portal_collections
       SET thumbnail_due_at = CASE
               WHEN thumbnail_due_at IS NULL OR thumbnail_due_at > now() THEN now()
               ELSE thumbnail_due_at
           END
     WHERE id = ANY(ids);
    IF FOUND THEN
        PERFORM pg_notify('thumbnail_due', 'portal_collections');
    END IF;
END
$$;
