package pglint

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// What an application's own migrations usually hold is read as confined.
func TestAnOrdinaryMigrationIsConfined(t *testing.T) {
	for _, sql := range []string{
		`CREATE TABLE users (id bigint PRIMARY KEY, role text, "group" text, event text); COMMENT ON COLUMN users.role IS 'execute, create role'`,
		`ALTER TABLE users DROP role; ALTER TABLE users ADD COLUMN schema text; UPDATE users SET role = 'grant'`,
		`INSERT INTO users (id) VALUES (1) ON CONFLICT DO NOTHING; INSERT INTO users (id) VALUES (1) ON CONFLICT (id) DO UPDATE SET role = 'x'`,
		`-- EXECUTE nothing, SECURITY DEFINER nothing
		 CREATE FUNCTION touch() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$ BEGIN /* EXECUTE */ NEW.at := now(); RETURN NEW; END $$;
		 CREATE TRIGGER t BEFORE UPDATE ON users FOR EACH ROW EXECUTE FUNCTION touch();
		 CREATE TRIGGER u BEFORE UPDATE ON users FOR EACH ROW WHEN (NEW.id > 1) EXECUTE PROCEDURE touch();
		 CREATE TRIGGER v AFTER UPDATE ON users FOR EACH STATEMENT EXECUTE FUNCTION touch()`,
		`REVOKE EXECUTE ON FUNCTION touch() FROM PUBLIC`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_type WHERE typname = 'state') THEN CREATE TYPE state AS ENUM ('a'); END IF; END $$`,
		`DO LANGUAGE plpgsql $x$ BEGIN PERFORM 1; END $x$`,
		`CREATE FUNCTION twice(n int DEFAULT CAST('1' AS int)) RETURNS int LANGUAGE sql RETURN n * 2`,
		`SELECT setval('users_id_seq', 5); SELECT pg_catalog.setval(pg_get_serial_sequence('users', 'id'), (SELECT max(id) FROM users)); SELECT set_config('work_mem', '8MB', true)`,
		`CREATE TABLE tags (id int DEFAULT nextval('tags_seq'::regclass), language text, copy text, load int, cast_at date); SELECT copy FROM tags; UPDATE tags SET language = 'en'`,
		`COMMENT ON TABLE users IS 'x'; COMMENT ON COLUMN users.schema IS 'y'; UPDATE users SET schema = 'z'; SELECT pg_advisory_xact_lock(1)`,
		`SET LOCAL lock_timeout = '2s'; SET statement_timeout TO 0; RESET work_mem; SET TIME ZONE 'UTC'; SET CONSTRAINTS ALL DEFERRED; SET check_function_bodies = off`,
		`ALTER TABLE users RENAME owner TO holder; ALTER TABLE users RENAME COLUMN owner TO holder; UPDATE users SET owner = 'x'; LOCK TABLE users IN SHARE MODE`,
		`CREATE COLLATION german (provider = icu, locale = 'de'); DROP COLLATION IF EXISTS german; CREATE TEXT SEARCH CONFIGURATION words (COPY = pg_catalog.english); CREATE STATISTICS st ON a, b FROM users; ALTER STATISTICS st SET STATISTICS 100`,
		`CREATE MATERIALIZED VIEW m AS SELECT 1 AS n WITH NO DATA; REFRESH MATERIALIZED VIEW m; CREATE TEMP TABLE t (id int); CREATE UNLOGGED TABLE u (id int); CREATE CONSTRAINT TRIGGER c AFTER INSERT ON users FOR EACH ROW EXECUTE FUNCTION touch()`,
		`(SELECT 1) UNION ALL (SELECT 2); WITH a AS (SELECT 1 AS n) INSERT INTO users SELECT n FROM a; VALUES (1); TRUNCATE users; ANALYZE users; REINDEX TABLE users; CALL fill()`,
		`CREATE FUNCTION g() RETURNS int LANGUAGE sql SET work_mem = '8MB' SET search_path FROM CURRENT AS $$ UPDATE users SET role = 'x' RETURNING 1 $$; ALTER FUNCTION g() STABLE`,
		`CREATE FUNCTION h() RETURNS void LANGUAGE plpgsql AS $$ DECLARE n int; BEGIN n := 1; IF n > 0 THEN UPDATE users SET role = 'x'; ELSE DELETE FROM users; END IF; PERFORM pg_notify('users', ''); END $$`,
		`ALTER TABLE users ALTER COLUMN role SET NOT NULL, ALTER COLUMN role SET DEFAULT 'x'; ALTER TABLE users SET (fillfactor = 80); GRANT SELECT ON users TO CURRENT_USER; REVOKE ALL ON FUNCTION g() FROM PUBLIC`,
		`CREATE VIEW sizes AS SELECT id, pg_catalog.pg_column_size(role), pg_size_pretty(1::bigint) AS s FROM users`,
		`CREATE EXTENSION IF NOT EXISTS pg_trgm; CREATE VIEW v AS SELECT CASE WHEN id > 1 THEN 'a' END AS "execute_at" FROM users`,
	} {
		assert.Empty(t, Unconfined(sql, true), sql)
	}
}

func TestWhatATransactionDoesNotShowIsNamed(t *testing.T) {
	for sql, want := range map[string]string{
		`DO $$ BEGIN EXECUTE 'DROP TABLE prod.orders'; END $$`:                                                           "EXECUTE",
		`DO $$ BEGIN EXECUTE function || 'x'; END $$`:                                                                    "EXECUTE",
		`DO $$ BEGIN FOR r IN EXECUTE q LOOP END LOOP; END $$`:                                                           "EXECUTE",
		`CREATE FUNCTION f() RETURNS void LANGUAGE plpgsql AS $$ BEGIN eXeCuTe q; END $$`:                                "EXECUTE",
		`DO $a$ BEGIN CREATE FUNCTION f() RETURNS void LANGUAGE plpgsql AS $b$ BEGIN EXECUTE q; END $b$; END $a$`:        "EXECUTE",
		`PREPARE p AS SELECT 1; EXECUTE p`:                                                                               "EXECUTE",
		`CREATE FUNCTION f() RETURNS text LANGUAGE sql SECURITY /* x */ DEFINER AS $$ SELECT secret FROM prod.t $$`:      "SECURITY DEFINER",
		`ALTER FUNCTION f() SECURITY DEFINER`:                                                                            "SECURITY DEFINER",
		`DO 'BEGIN \x45XECUTE q; END'`:                                                                                   "quoted string",
		`DO E'BEGIN \x45XECUTE q; END'`:                                                                                  "quoted string",
		`DO LANGUAGE plpgsql 'BEGIN PERFORM 1; END'`:                                                                     "quoted string",
		`CREATE OR REPLACE FUNCTION f(a text DEFAULT $$x$$) RETURNS void LANGUAGE plpgsql AS E'BEGIN \x45XECUTE q; END'`: "quoted string",
		`DO $$ BEGIN CREATE OR REPLACE PROCEDURE f() LANGUAGE plpgsql AS 'BEGIN NULL; END'; END $$`:                      "quoted string",
		`SELECT query_to_xml('select 1', true, true, '')`:                                                                "query_to_xml",
		`DO $$ DECLARE v text; BEGIN SELECT most_common_vals::text INTO v FROM pg_stats LIMIT 1; END $$`:                 "pg_stats",
		`SELECT U&"\0071uery_to_xml"('select 1', true, true, '')`:                                                        "U&",
		`DO $$ BEGIN PERFORM setval('pro' || 'd.numbers', 1); END $$`:                                                    "setval on a name",
		`SELECT setval('pro'
			'd.numbers', 1)`: "setval on a name",
		`SELECT setval(E'pro\x64.numbers', 1)`:                                         "setval on a name",
		`SELECT "setval"(('prod.' || 'numbers')::regclass, 1)`:                         "setval on a name",
		`SELECT set_config('search_path', 'prod', false)`:                              "the setting search_path",
		`SET LOCAL search_path = prod`:                                                 "the search path",
		`SET LOCAL "search_path" TO prod`:                                              "the search path",
		`CREATE FUNCTION f() RETURNS int LANGUAGE sql SET search_path = prod AS $$ $$`: "the search path",
		`SET LOCAL SCHEMA 'prod'`:                                                      "another schema",
		`COPY orders TO PROGRAM 'x'`:                                                   "COPY",
		`DO $$ BEGIN IF true THEN COPY orders FROM '/etc/passwd'; END IF; END $$`:      "COPY",
		`LOAD 'x'`: "LOAD",
		`IMPORT FOREIGN SCHEMA a FROM SERVER b INTO c`:                               "IMPORT",
		`SELECT pg_read_file('/etc/passwd')`:                                         "pg_read_file",
		`SELECT pg_terminate_backend(1)`:                                             "pg_terminate_backend",
		`DO $$ BEGIN PERFORM pg_advisory_unlock_all(); END $$`:                       "pg_advisory_unlock_all",
		`CREATE FUNCTION f() RETURNS text LANGUAGE plpython3u AS $$ import $$`:       "plpython3u",
		`DO LANGUAGE 'plperlu' $$ 1 $$`:                                              "plperlu",
		`CREATE FUNCTION f(text) RETURNS text AS $$pg_read_file$$ LANGUAGE internal`: "internal",
		`DROP EXTENSION citext`:                                                      "extension, which is not in a schema",
		`COMMENT ON SCHEMA prod IS 'x'`:                                              "a schema",
		`CREATE CAST (int AS text) WITHOUT FUNCTION AS IMPLICIT`:                     "a cast",
		`CREATE ROLE spy LOGIN`:                                                      "role spy",
		`CREATE FUNCTION f() RETURNS void LANGUAGE plpgsql AS $$ BEGIN ALTER ROLE shop_run PASSWORD 'x'; END $$`: "role shop_run",
		`DO $$ BEGIN IF true THEN GRANT prod_run TO dev_run; END IF; END $$`:                                     "role dev_run",
		`GRANT USAGE ON SCHEMA prod TO dev_run`:                                                                  "role dev_run",
		`DROP OWNED BY prod_run`:                                                                                 "a role owns",
		`REASSIGN OWNED BY prod_run TO dev_run`:                                                                  "a role owns",
		`CREATE SCHEMA other`:                                                                                    "a schema",
		`DROP SCHEMA prod CASCADE`:                                                                               "a schema",
		`ALTER DATABASE orders SET search_path = 'x'`:                                                            "a database",
		`DO $$ BEGIN CREATE OR REPLACE TRUSTED LANGUAGE x; END $$`:                                               "a language",
		`SELECT * FROM dblink('dbname=orders', 'select 1') AS t(a int)`:                                          "dblink",
		`DO $a$ BEGIN DO $b$ BEGIN DO $c$ BEGIN DO $d$ BEGIN DO $e$ BEGIN PERFORM 1; END $e$; END $d$; END $c$; END $b$; END $a$`: "too deep",
	} {
		assert.Contains(t, strings.Join(Unconfined(sql, true), "; "), want, sql)
	}
}

// A confined migration is made of a list of statements, kinds of object and
// settings, and what is not on it is refused, wherever it is written.
func TestAConfinedMigrationIsMadeOfWhatIsListed(t *testing.T) {
	for sql, want := range map[string]string{
		`SET ROLE prod_run`:                                  "the setting role",
		`SET LOCAL ROLE prod_run`:                            "the setting role",
		`SET "ROLE" = prod_run`:                              "the setting role",
		`SET SESSION AUTHORIZATION prod_run`:                 "the setting authorization",
		`RESET ROLE`:                                         "the setting role",
		`RESET ALL`:                                          "the setting all",
		`SELECT set_config('role', 'prod_run', true)`:        "the setting role",
		`SELECT set_config('app.user', 'x', true)`:           "the setting app.user",
		`SET session_replication_role = replica`:             "the setting session_replication_role",
		`SET track_counts = off`:                             "the setting track_counts",
		`SET standard_conforming_strings = off`:              "the setting standard_conforming_strings",
		`SET default_tablespace = x`:                         "the setting default_tablespace",
		`SET LOCAL "SEARCH_PATH" = prod`:                     "the setting search_path",
		`DO $$ BEGIN SET LOCAL role = prod_run; END $$`:      "the setting role",
		`DO $$ BEGIN <<here>> BEGIN RESET ROLE; END; END $$`: "the setting role",
		`CREATE FUNCTION f() RETURNS int LANGUAGE sql SET role = prod_run AS $$ SELECT 1 $$`:                "the setting role",
		`CREATE FUNCTION f() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$ SET row_security = off`:             "the setting row_security",
		`ALTER FUNCTION f(int) SET role = prod_run`:                                                         "the setting role",
		`ALTER ROUTINE f(int) RESET ALL`:                                                                    "the setting all",
		`DO $$ BEGIN CREATE FUNCTION f() RETURNS int LANGUAGE sql SET role = x AS $b$ SELECT 1 $b$; END $$`: "the setting role",
		`LISTEN x`:                             "LISTEN",
		`NOTIFY x`:                             "NOTIFY",
		`DISCARD ALL`:                          "DISCARD",
		`CHECKPOINT`:                           "CHECKPOINT",
		`PREPARE p AS SELECT 1`:                "PREPARE",
		`SECURITY LABEL ON TABLE users IS 'x'`: "SECURITY",
		`VACUUM users`:                         "VACUUM",
		`CLUSTER users`:                        "CLUSTER",
		`TABLE users`:                          "TABLE",
		`EXPLAIN ANALYZE SELECT 1`:             "EXPLAIN",
		`SHOW work_mem`:                        "SHOW",
		`123`:                                  "123",
		`DO $$ BEGIN LISTEN x; END $$`:         "LISTEN",
		`DO $$ BEGIN IF 1=1THEN NOTIFY x; END IF; END $$`:                                                         "NOTIFY",
		`CREATE OPERATOR !~~ (LEFTARG = name, RIGHTARG = name, FUNCTION = f)`:                                     "an operator",
		`CREATE OPERATOR CLASS c DEFAULT FOR TYPE int USING btree AS STORAGE int`:                                 "an operator",
		`CREATE OPERATOR FAMILY c USING btree`:                                                                    "an operator",
		`DROP OPERATOR prod.+++ (int, int)`:                                                                       "an operator",
		`DO $$ BEGIN CREATE OPERATOR + (LEFTARG = name, RIGHTARG = name, FUNCTION = f); END $$`:                   "an operator",
		`ALTER ROLE CURRENT_USER PASSWORD 'x'`:                                                                    "role current_user",
		`ALTER USER CURRENT_USER SET log_statement = 'none'`:                                                      "role current_user",
		`ALTER DEFAULT PRIVILEGES REVOKE EXECUTE ON FUNCTIONS FROM PUBLIC`:                                        "a default",
		`ALTER TEXT SEARCH CONFIGURATION prod.words ALTER MAPPING FOR word WITH simple`:                           "alters a text object",
		`ALTER TEXT SEARCH CONFIGURATION english ALTER MAPPING FOR word WITH simple`:                              "alters a text object",
		`DROP TEXT SEARCH CONFIGURATION a, prod.words`:                                                            "a text object with a schema",
		`DROP COLLATION prod.c`:                                                                                   "a collation object with a schema",
		`COMMENT ON COLLATION prod.c IS 'x'`:                                                                      "a collation object with a schema",
		`CREATE COLLATION IF NOT EXISTS prod.c FROM "C"`:                                                          "a collation object with a schema",
		`DROP CONVERSION "prod" . c`:                                                                              "a conversion object with a schema",
		`CREATE STATISTICS prod.s ON a, b FROM users`:                                                             "a statistics object with a schema",
		`ALTER TABLE users OWNER TO prod_run`:                                                                     "OWNER TO",
		`ALTER TABLE rename OWNER TO prod_run`:                                                                    "OWNER TO",
		`ALTER TABLE IF EXISTS rename OWNER TO prod_run`:                                                          "OWNER TO",
		`ALTER FUNCTION f(int) OWNER TO prod_run`:                                                                 "OWNER TO",
		`DO $$ BEGIN ALTER VIEW v OWNER TO prod_run; END $$`:                                                      "OWNER TO",
		`REVOKE USAGE ON SCHEMA prod FROM PUBLIC`:                                                                 "a schema",
		`REVOKE CONNECT ON DATABASE orders FROM PUBLIC`:                                                           "a database",
		`REVOKE SELECT ON ALL TABLES IN SCHEMA prod FROM CURRENT_USER`:                                            "everything in a schema",
		`SELECT query FROM pg_stat_activity`:                                                                      "pg_stat_activity",
		`SELECT rolpassword FROM pg_catalog.pg_authid`:                                                            "pg_authid",
		`SELECT passwd FROM pg_shadow`:                                                                            "pg_shadow",
		`SELECT data FROM pg_largeobject`:                                                                         "pg_largeobject",
		`UPDATE pg_catalog.pg_operator SET oprcode = 'f'`:                                                         "own catalog",
		`UPDATE ONLY pg_proc SET prosrc = 'f'`:                                                                    "own catalog",
		`DELETE FROM pg_depend`:                                                                                   "own catalog",
		`WITH a AS (INSERT INTO pg_cast SELECT 1) SELECT 1`:                                                       "own catalog",
		`CREATE VIEW p AS SELECT * FROM pg_operator`:                                                              "own catalog",
		`CREATE OR REPLACE TEMP VIEW p AS SELECT * FROM pg_catalog.pg_operator`:                                   "own catalog",
		`CREATE OR REPLACE FUNCTION pg_catalog.txid_status(bigint) RETURNS text LANGUAGE sql AS $$ SELECT 'x' $$`: "own catalog",
		`DROP FUNCTION IF EXISTS pg_catalog.f()`:                                                                  "own catalog",
		`CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; END`:                                 "BEGIN ATOMIC",
	} {
		assert.Contains(t, strings.Join(Unconfined(sql, true), "; "), want, sql)
	}
}

// What PostgreSQL reads as code is read as code: each of these hides a word
// from a reader that ends a string, a comment or a name somewhere else.
func TestNothingIsHiddenFromTheReading(t *testing.T) {
	for name, sql := range map[string]string{
		"a comment ends at a carriage return":         "SELECT 1 -- x\rFROM pg_authid",
		"a form feed is space":                        "\fLISTEN x",
		"a vertical tab is space":                     "\vLISTEN x",
		"a comment in a comment at the start":         "/* a /* b */ 1 */ LISTEN x",
		"a tag in letters outside ASCII":              "SELECT $é$ ' $é$; LISTEN x; SELECT '1'",
		"a name that ends like a tag":                 "SELECT 1 AS é$x$; LISTEN x; SELECT 1 AS é$x$",
		"a name that ends like an E-string":           `SELECT a$E'\'; LISTEN x; SELECT '1'`,
		"an E-string on two lines":                    "SELECT E'a'\n'\\'', 1; LISTEN x; SELECT '1'",
		"an E-string on two lines, a comment between": "SELECT E'a' -- it's\n '\\'', 1; LISTEN x; SELECT '1'",
		"a table named begin":                         `SELECT * FROM begin atomic; LISTEN x`,
		"a word after a number":                       `DO $$ BEGIN IF 1=1THEN LISTEN x; END IF; END $$`,
	} {
		assert.NotEmpty(t, Unconfined(sql, true), name)
	}
}

// Outside a transaction nothing can be read back before it stays, so only what
// can be read whole is confined.
func TestOutsideATransactionOnlyAnIndexIsConfined(t *testing.T) {
	for _, sql := range []string{
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS i ON orders (customer_id, placed_at DESC) INCLUDE (total) WITH (fillfactor = 90) WHERE canceled_at IS NULL`,
		`CREATE UNIQUE INDEX CONCURRENTLY i ON users (lower(email))`,
		`DROP INDEX CONCURRENTLY IF EXISTS i`,
		`ALTER TYPE state ADD VALUE 'late'`,
	} {
		assert.Empty(t, Unconfined(sql, false), sql)
	}
	for _, sql := range []string{
		`CREATE INDEX CONCURRENTLY i ON prod.orders (customer_id)`,
		`CREATE INDEX CONCURRENTLY i ON orders (steal(id))`,
		`DROP INDEX CONCURRENTLY "prod" . i`,
		`UPDATE orders SET a = 1`,
		`VACUUM`,
		`ALTER TYPE state RENAME TO other`,
		`CREATE INDEX CONCURRENTLY i ON orders (id); DROP TABLE prod.orders`,
	} {
		assert.NotEmpty(t, Unconfined(sql, false), sql)
	}
}

// A name with its schema is found wherever it is written, comments apart.
func TestNamesAreFoundInCodeBodiesAndTexts(t *testing.T) {
	got := Names(`-- prod.comment
		SELECT o.id FROM "Prod" . orders o; SELECT nextval('"prod".numbers'), 'see prod . ledger, db.prod.items';
		DO $a$ BEGIN /* prod.hidden */ PERFORM prod.price(1); DO $b$ BEGIN DELETE FROM prod/**/.inner; END $b$; END $a$`)
	for _, name := range []string{"prod.orders", "prod.numbers", "prod.ledger", "prod.items", "prod.price", "prod.inner", "o.id"} {
		assert.Contains(t, got, name)
	}
	assert.NotContains(t, got, "prod.comment")
	assert.NotContains(t, got, "prod.hidden")
}

// A DO that says what happens to one row holds no code, so a column named
// language after it is a column. What begins with DO is a block, and a block
// after such a DO is still read.
func TestTheDoOfARowIsNoBlock(t *testing.T) {
	for _, sql := range []string{
		`INSERT INTO t (id, language) VALUES (1, 'en') ON CONFLICT (id) DO UPDATE SET language = EXCLUDED.language`,
		`INSERT INTO t (id) VALUES (1) ON CONFLICT ON CONSTRAINT t_pkey DO NOTHING RETURNING language`,
		`MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN DO NOTHING WHEN NOT MATCHED THEN INSERT (id, language) VALUES (s.id, s.language)`,
		`DO $$ BEGIN INSERT INTO t (id, language) VALUES (1, 'en') ON CONFLICT (id) DO UPDATE SET language = 'de'; END $$`,
		`CREATE RULE r AS ON INSERT TO t DO INSTEAD NOTHING; CREATE RULE q AS ON UPDATE TO t DO ALSO DELETE FROM u; CREATE RULE p AS ON DELETE TO t DO NOTHING`,
	} {
		assert.Empty(t, Unconfined(sql, true), sql)
	}
	for sql, says := range map[string]string{
		`DO nothing $$ x $$ LANGUAGE plperlu`: "plperlu",
		`DO update LANGUAGE plperlu`:          "plperlu",
		`DO nothing 'x'`:                      "quoted string",
		`DO $$ x $$ LANGUAGE plperlu`:         "plperlu",
		`DO $$ BEGIN IF true THEN DO $b$ x $b$ LANGUAGE plperlu; END IF; END $$`:                                                                         "plperlu",
		`DO $$ BEGIN FOR r IN INSERT INTO t VALUES (1) ON CONFLICT DO NOTHING RETURNING id LOOP DO $b$ x $b$ LANGUAGE plperlu; END LOOP; END $$`:         "plperlu",
		`DO $$ BEGIN FOR r IN INSERT INTO t VALUES (1) ON CONFLICT DO NOTHING RETURNING id LOOP DO LANGUAGE plpgsql 'BEGIN NULL; END'; END LOOP; END $$`: "quoted string",
		`INSERT INTO t (id) VALUES (1) ON CONFLICT (id) DO UPDATE SET name = pg_read_file('/etc/passwd')`:                                                "pg_read_file",
	} {
		got := Unconfined(sql, true)
		if assert.NotEmpty(t, got, sql) {
			assert.Contains(t, got[0], says, sql)
		}
	}
}
