-- A resource folder has no row of its own id: it is named by its library and
-- its path, "global/<path>" or "<scope>/<scope id>/<path>". Its attributes, and
-- its place in a project, follow a move and go with a delete (#3157), for the
-- folder at was and every folder beneath it. is_at is NULL for a delete.
--
-- A move is made in two steps because renaming a/b to a turns a/b/b into a/b,
-- which another row still holds. A folder already at the new path keeps what it
-- has, and takes from the moved one only what it has not.
CREATE OR REPLACE FUNCTION resource_folder_moved(was TEXT, is_at TEXT) RETURNS VOID AS $$
BEGIN
    IF is_at IS NULL THEN
        DELETE FROM item_attribute_groups WHERE item_kind = 'resource_folder' AND (item_id = was OR starts_with(item_id, was || '/'));
        DELETE FROM item_attribute_values WHERE item_kind = 'resource_folder' AND (item_id = was OR starts_with(item_id, was || '/'));
        RETURN;
    END IF;
    UPDATE item_attribute_groups SET item_id = 'moving:' || is_at || substr(item_id, length(was) + 1)
     WHERE item_kind = 'resource_folder' AND (item_id = was OR starts_with(item_id, was || '/'));
    UPDATE item_attribute_values SET item_id = 'moving:' || is_at || substr(item_id, length(was) + 1)
     WHERE item_kind = 'resource_folder' AND (item_id = was OR starts_with(item_id, was || '/'));
    UPDATE project_links SET item_id = 'moving:' || is_at || substr(item_id, length(was) + 1)
     WHERE kind = 'resource_folder' AND (item_id = was OR starts_with(item_id, was || '/'));

    DELETE FROM item_attribute_groups m WHERE m.item_kind = 'resource_folder' AND starts_with(m.item_id, 'moving:') AND EXISTS (
        SELECT 1 FROM item_attribute_groups h WHERE h.item_kind = m.item_kind AND h.item_id = substr(m.item_id, 8) AND h.group_id = m.group_id);
    DELETE FROM item_attribute_values m WHERE m.item_kind = 'resource_folder' AND starts_with(m.item_id, 'moving:') AND EXISTS (
        SELECT 1 FROM item_attribute_values h WHERE h.item_kind = m.item_kind AND h.item_id = substr(m.item_id, 8) AND h.attribute_id = m.attribute_id);
    DELETE FROM project_links m WHERE m.kind = 'resource_folder' AND starts_with(m.item_id, 'moving:') AND EXISTS (
        SELECT 1 FROM project_links h WHERE h.kind = m.kind AND h.item_id = substr(m.item_id, 8) AND h.project_id = m.project_id);

    UPDATE item_attribute_groups SET item_id = substr(item_id, 8) WHERE item_kind = 'resource_folder' AND starts_with(item_id, 'moving:');
    UPDATE item_attribute_values SET item_id = substr(item_id, 8) WHERE item_kind = 'resource_folder' AND starts_with(item_id, 'moving:');
    UPDATE project_links SET item_id = substr(item_id, 8) WHERE kind = 'resource_folder' AND starts_with(item_id, 'moving:');
END;
$$ LANGUAGE plpgsql;
