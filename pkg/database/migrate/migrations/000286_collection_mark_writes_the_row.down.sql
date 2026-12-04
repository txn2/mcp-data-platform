CREATE OR REPLACE FUNCTION thumbnail_mark_collections_due(ids TEXT[]) RETURNS void
    LANGUAGE plpgsql AS $$
BEGIN
    UPDATE portal_collections SET thumbnail_due_at = now()
     WHERE id = ANY(ids) AND (thumbnail_due_at IS NULL OR thumbnail_due_at > now());
    IF FOUND THEN
        PERFORM pg_notify('thumbnail_due', 'portal_collections');
    END IF;
END
$$;
