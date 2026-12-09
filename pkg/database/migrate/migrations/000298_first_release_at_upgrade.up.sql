-- 000298: the last environment an upgrade made released_only, never having
-- had a release, keeps running what it ran (#2967).
--
-- 000290 set released_only on every application environment that required
-- approval. Until then a last environment with no release ran each script's
-- newest version (its released version where one was held), so on one that
-- had never been released the upgrade refused every run. Here such an
-- environment gets its first release, made by the upgrade: it pins the
-- version of each script and asset it was running, and the environment runs
-- it. released_only and who_may_release are left as they are, so every later
-- save waits for a person's release as 000290 meant.
--
-- The release holds the highest migration the environment's schema has
-- applied, read from the migration history, so a later rollback to it
-- reverts nothing that is applied now. A deployment applying 290 and this
-- together gets the same result.
CREATE TEMP TABLE first_release_298 ON COMMIT DROP AS
SELECT e.application_id,
       e.name,
       COALESCE((SELECT MAX(r.number) FROM application_releases r WHERE r.application_id = e.application_id), 0) + 1 AS number,
       COALESCE(
           (SELECT MAX(v.version) FROM (
               SELECT DISTINCT ON (ev.version) ev.version, ev.event
                 FROM appdb_migration_events ev
                WHERE ev.connection = a.connection
                  AND ev.schema_name = COALESCE(NULLIF(e.schema_name, ''), a.schema_name)
                  AND ev.event IN ('applied', 'reverted')
                ORDER BY ev.version, ev.at DESC, ev.id DESC) v
             WHERE v.event = 'applied'),
           (SELECT r.migration_version FROM application_releases r
             WHERE r.application_id = e.application_id ORDER BY r.number DESC LIMIT 1),
           0) AS migration_version
  FROM application_environments e
  JOIN applications a ON a.id = e.application_id
 WHERE e.released_only
   AND e.release = 0
   AND e.position = (SELECT MAX(x.position) FROM application_environments x WHERE x.application_id = e.application_id)
   AND EXISTS (SELECT 1 FROM application_parts p WHERE p.application_id = e.application_id AND p.kind IN ('script', 'asset'));

INSERT INTO application_releases (application_id, number, action, migration_version, changes, note, created_by)
SELECT t.application_id, t.number, 'release', t.migration_version, '{}'::jsonb,
       'Made by the upgrade: the versions ' || t.name || ' was running when it began to run only released versions.',
       'platform-upgrade'
  FROM first_release_298 t;

INSERT INTO application_release_pins (application_id, number, kind, part_id, version)
SELECT t.application_id, t.number, 'script', p.part_id, COALESCE(NULLIF(s.released_version, 0), s.version)
  FROM first_release_298 t
  JOIN application_parts p ON p.application_id = t.application_id AND p.kind = 'script'
  JOIN scripts s ON s.id::text = p.part_id
 WHERE COALESCE(NULLIF(s.released_version, 0), s.version) > 0;

INSERT INTO application_release_pins (application_id, number, kind, part_id, version)
SELECT t.application_id, t.number, 'asset', p.part_id,
       COALESCE(NULLIF(pa.released_version, 0), NULLIF(pa.published_version, 0), pa.current_version)
  FROM first_release_298 t
  JOIN application_parts p ON p.application_id = t.application_id AND p.kind = 'asset'
  JOIN portal_assets pa ON pa.id = p.part_id
 WHERE COALESCE(NULLIF(pa.released_version, 0), NULLIF(pa.published_version, 0), pa.current_version) > 0;

UPDATE application_environments e
   SET release = t.number, updated_by = 'platform-upgrade', updated_at = NOW()
  FROM first_release_298 t
 WHERE e.application_id = t.application_id AND e.name = t.name AND e.release = 0;

UPDATE applications a SET current_release = t.number, updated_at = NOW()
  FROM first_release_298 t
 WHERE a.id = t.application_id;

UPDATE scripts s SET released_version = pin.version
  FROM application_release_pins pin
  JOIN first_release_298 t ON t.application_id = pin.application_id AND t.number = pin.number
 WHERE pin.kind = 'script' AND s.id::text = pin.part_id;

UPDATE portal_assets pa SET released_version = pin.version
  FROM application_release_pins pin
  JOIN first_release_298 t ON t.application_id = pin.application_id AND t.number = pin.number
 WHERE pin.kind = 'asset' AND pa.id = pin.part_id;

DROP TABLE IF EXISTS first_release_298;
