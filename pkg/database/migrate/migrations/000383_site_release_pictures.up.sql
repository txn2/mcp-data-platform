-- The picture the tile worker drew of each release (#3384, #3392), kept when the environment moves on:
-- site_tiles holds only the release an environment serves now.
CREATE TABLE IF NOT EXISTS site_release_pictures (
    site_id        TEXT        NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    release_number INTEGER     NOT NULL,
    environment    TEXT        NOT NULL,
    tile_key       TEXT        NOT NULL,
    drawn_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (site_id, release_number, environment)
);
-- The pictures of the releases that are online already.
INSERT INTO site_release_pictures (site_id, release_number, environment, tile_key, drawn_at)
SELECT site_id, drawn_release, environment, tile_key, COALESCE(drawn_at, NOW()) FROM site_tiles WHERE drawn_release IS NOT NULL AND tile_key <> ''
ON CONFLICT DO NOTHING;
