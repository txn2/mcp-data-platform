-- 000427: a first release an upgrade made says what its own environment's
-- schema had applied (#3708).
--
-- 000298 and 000333 gave the last environment of an application, never
-- released, a first release. Where that environment's schema had no migration
-- applied, they recorded the migration version of the application's newest
-- release, which another environment ran. The release then claimed tables that
-- were never made there, and the environment's endpoints ran against them.
--
-- Each of those releases now records what was applied to its environment's
-- schema when it was made: the migrations whose last event by then is
-- 'applied', or the version the schema had when the application took it on, 0
-- for none. An application that holds no schema is left as it is.
CREATE TEMP TABLE first_release_427 ON COMMIT DROP AS
SELECT r.application_id, r.number, e.name, r.migration_version AS recorded,
       GREATEST(
           (SELECT COALESCE(MAX(v.version), 0) FROM (
               SELECT DISTINCT ON (ev.version) ev.version, ev.event
                 FROM appdb_migration_events ev
                WHERE ev.connection = a.connection
                  AND ev.schema_name = COALESCE(NULLIF(e.schema_name, ''), a.schema_name)
                  AND ev.event IN ('applied', 'reverted')
                  AND ev.at <= r.created_at
                ORDER BY ev.version, ev.at DESC, ev.id DESC) v
             WHERE v.event = 'applied'),
           CASE WHEN a.schema_added_at > r.created_at THEN 0 ELSE a.schema_adopted_version END) AS applied,
       EXISTS (SELECT 1 FROM (
               SELECT DISTINCT ON (ev.version) ev.event
                 FROM appdb_migration_events ev
                WHERE ev.connection = a.connection
                  AND ev.schema_name = COALESCE(NULLIF(e.schema_name, ''), a.schema_name)
                  AND ev.event IN ('applied', 'reverted')
                ORDER BY ev.version, ev.at DESC, ev.id DESC) v
             WHERE v.event = 'applied') AS has_tables
  FROM application_releases r
  JOIN applications a ON a.id = r.application_id
  JOIN application_environments e ON e.application_id = r.application_id
   AND e.position = (SELECT MAX(x.position) FROM application_environments x WHERE x.application_id = r.application_id)
 WHERE r.created_by = 'platform-upgrade'
   AND a.schema_name <> '';

UPDATE application_releases r SET migration_version = t.applied
  FROM first_release_427 t
 WHERE r.application_id = t.application_id AND r.number = t.number AND r.migration_version <> t.applied;

-- An environment that still runs such a release, and has none of the migrations
-- it claimed, never ran the application: it is not released, as it was before
-- the upgrade, and nothing holds the application's scripts and assets at it.
DELETE FROM first_release_427 t
 WHERE t.recorded = 0 OR t.applied > 0 OR t.has_tables
    OR NOT EXISTS (SELECT 1 FROM application_environments e
                    WHERE e.application_id = t.application_id AND e.name = t.name AND e.release = t.number);

UPDATE application_environments e SET release = 0, updated_at = NOW()
  FROM first_release_427 t
 WHERE e.application_id = t.application_id AND e.name = t.name;

UPDATE applications a SET current_release = 0, updated_at = NOW()
  FROM first_release_427 t
 WHERE a.id = t.application_id AND a.current_release = t.number;

UPDATE scripts s SET released_version = NULL
  FROM application_release_pins pin
  JOIN first_release_427 t ON t.application_id = pin.application_id AND t.number = pin.number
 WHERE pin.kind = 'script' AND s.id::text = pin.part_id;

UPDATE portal_assets pa SET released_version = NULL
  FROM application_release_pins pin
  JOIN first_release_427 t ON t.application_id = pin.application_id AND t.number = pin.number
 WHERE pin.kind = 'asset' AND pa.id = pin.part_id;

DROP TABLE IF EXISTS first_release_427;
