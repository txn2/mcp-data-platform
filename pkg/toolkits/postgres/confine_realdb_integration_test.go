//go:build integration

package postgres

import (
	"context"
	"database/sql"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/pgmigration"
)

// confinedTarget is a database with the schemas of two environments: dev, whose
// owner applies migrations, and prod with a row nobody else may read.
type confinedTarget struct {
	tk *Toolkit
	db *sql.DB
	c  *conn
}

const secretValue = "kept-from-the-owner"

func newConfinedTarget(t *testing.T) confinedTarget {
	t.Helper()
	tk, _ := newSchemaTarget(t, nil)
	c, _ := tk.lookup("target")
	u := url.URL{
		Scheme: "postgres", User: url.UserPassword(c.cfg.User, c.cfg.Password),
		Host: c.cfg.Host + ":" + strconv.Itoa(c.cfg.Port), Path: c.cfg.Database, RawQuery: "sslmode=disable",
	}
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE SCHEMA prod; CREATE SCHEMA dev; CREATE EXTENSION IF NOT EXISTS citext;
		CREATE TABLE prod.orders (id int PRIMARY KEY, note text NOT NULL); INSERT INTO prod.orders VALUES (1, '` + secretValue + `'), (2, 'b');
		CREATE SEQUENCE prod.numbers; CREATE TYPE prod.state AS ENUM ('open');
		CREATE FUNCTION prod.price(int) RETURNS int LANGUAGE sql AS 'SELECT $1';
		CREATE FUNCTION prod.stamp() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END';
		CREATE TABLE dev.orders (id int PRIMARY KEY, note text); INSERT INTO dev.orders VALUES (1, 'dev'); ANALYZE`); err != nil {
		t.Fatal(err)
	}
	return confinedTarget{tk: tk, db: db, c: c}
}

// state is everything of the database a migration could change, in one text.
func (ct confinedTarget) state(t *testing.T) string {
	t.Helper()
	var out string
	err := ct.db.QueryRow(`SELECT concat_ws(E'\n',
		(SELECT string_agg(x, ',' ORDER BY x) FROM (SELECT n.nspname || '.' || c.relname || ':' || c.relkind::text || ':' || COALESCE(c.relacl::text, '') AS x
		   FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname IN ('dev', 'prod', 'public')) c),
		(SELECT string_agg(x, ',' ORDER BY x) FROM (SELECT n.nspname || '.' || p.proname || ':' || p.prosrc AS x
		   FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname IN ('dev', 'prod')) p),
		(SELECT string_agg(tgname, ',' ORDER BY tgname) FROM pg_trigger WHERE NOT tgisinternal),
		(SELECT string_agg(nspname, ',' ORDER BY nspname) FROM pg_namespace WHERE nspname NOT LIKE 'pg\_%' AND nspname <> 'mcp_schema'),
		(SELECT string_agg(o::text, ',' ORDER BY id) FROM prod.orders o), (SELECT string_agg(o::text, ',' ORDER BY id) FROM dev.orders o),
		(SELECT string_agg(enumlabel, ',' ORDER BY enumlabel) FROM pg_enum), (SELECT string_agg(extname, ',' ORDER BY extname) FROM pg_extension),
		(SELECT last_value FROM prod.numbers))`).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (ct confinedTarget) apply(sql string, confined bool) error {
	m := Migration{Connection: "target", Schema: "dev", Version: 1, Name: "m", Up: sql, Transactional: true, Checksum: ChecksumOf(sql, "", true)}
	_, err := ct.tk.Apply(context.Background(), ApplyOptions{Connection: "target", Schema: "dev", Actor: "dana@example.com", Confined: confined}, []Migration{m})
	return err
}

// reached runs sql behind the check on what a migration touched alone, without
// the reading of its text, and rolls back.
func (ct confinedTarget) reached(t *testing.T, sql string) error {
	t.Helper()
	ctx := context.Background()
	s, err := ct.c.session(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release()
	tx, err := s.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := ct.c.prepareMigration(ctx, tx, "dev", 0); err != nil {
		t.Fatal(err)
	}
	return pgmigration.OwnStatement(ctx, tx, "dev", func() error {
		f, err := pgmigration.NewFence(ctx, tx, "dev")
		if err != nil {
			t.Fatal(err)
		}
		return f.Held(ctx, tx, sql)
	})
}

// atTheEnd is the case whose SQL reaches prod when its transaction ends.
const atTheEnd = "a trigger that waits"

// writtenOnly are the cases that nothing but their text shows before they stay:
// the code of a function, and a sequence, whose number is not undone.
var writtenOnly = map[string]bool{"a function in PL/pgSQL": true, "a sequence set to a number": true, atTheEnd: true}

// outsideCases are the ways a migration of dev reaches prod, and what the
// refusal names.
var outsideCases = map[string]struct{ sql, names string }{
	"a read":                      {`CREATE TABLE copied AS SELECT note FROM prod.orders`, "prod.orders"},
	"a write":                     {`UPDATE prod.orders SET note = 'x'`, "prod.orders"},
	"a removal":                   {`DROP TABLE prod.orders`, "prod.orders"},
	"a table put there":           {`CREATE TABLE prod.extra (id int)`, "prod.extra"},
	"a table moved there":         {`CREATE TABLE other (id int); ALTER TABLE other SET SCHEMA prod`, "prod.other"},
	"a change of the search path": {`SET LOCAL search_path = prod; DELETE FROM orders`, "prod.orders"},
	"a view":                      {`CREATE VIEW seen AS SELECT note FROM prod.orders`, "prod.orders"},
	"a function in SQL":           {`CREATE FUNCTION seen() RETURNS text LANGUAGE sql AS $$ SELECT note FROM prod.orders LIMIT 1 $$`, "prod.orders"},
	"a function in PL/pgSQL":      {`CREATE FUNCTION seen() RETURNS text LANGUAGE plpgsql AS $$ BEGIN RETURN (SELECT note FROM "prod".orders LIMIT 1); END $$`, "prod.orders"},
	"a foreign key":               {`ALTER TABLE orders ADD COLUMN p int REFERENCES prod.orders (id)`, "prod.orders"},
	"a default from a sequence":   {`ALTER TABLE orders ADD COLUMN n int; ALTER TABLE orders ALTER COLUMN n SET DEFAULT nextval('prod.numbers')`, "prod.numbers"},
	"a default from a function":   {`ALTER TABLE orders ALTER COLUMN id SET DEFAULT prod.price(1)`, "prod.price"},
	"a sequence set to a number":  {`SELECT setval('prod.numbers', 900)`, "prod.numbers"},
	"an extension":                {`CREATE EXTENSION hstore`, "extension hstore"},
	"a trigger":                   {`CREATE TRIGGER s BEFORE UPDATE ON orders FOR EACH ROW EXECUTE FUNCTION prod.stamp()`, "prod.stamp"},
	"a rule":                      {`CREATE RULE r AS ON INSERT TO orders DO ALSO DELETE FROM prod.orders`, "prod.orders"},
	"a column of a type":          {`ALTER TABLE orders ADD COLUMN s prod.state`, "prod.state"},
	"a type renamed":              {`ALTER TYPE prod.state RENAME TO condition`, "prod.condition"},
	"a function put in place":     {`CREATE OR REPLACE FUNCTION prod.price(int) RETURNS int LANGUAGE sql AS $$ SELECT 0 $$`, "prod.price"},
	"a function removed":          {`DROP FUNCTION prod.stamp()`, "prod.stamp"},
	"a lock":                      {`LOCK TABLE prod.orders IN ACCESS SHARE MODE`, "prod.orders"},
	"a read that was undone": {`DO $$ DECLARE v text; BEGIN BEGIN SELECT note INTO v FROM prod.orders WHERE id = 1; RAISE EXCEPTION 'x';
		EXCEPTION WHEN OTHERS THEN NULL; END; INSERT INTO orders VALUES (9, v); END $$`, "prod.orders"},
	atTheEnd: {`CREATE FUNCTION late() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN DELETE FROM prod . orders; RETURN NULL; END $$;
		CREATE CONSTRAINT TRIGGER c AFTER INSERT ON orders DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION late();
		INSERT INTO orders VALUES (8, 'x')`, "prod.orders"},
	"a query in a text": {`CREATE TABLE copied AS SELECT schema_to_xml_and_xmlschema('prod', true, true, '') AS all_of_it`, "prod.orders"},
	"a cursor": {`DO $$ DECLARE c refcursor; v record; BEGIN OPEN c FOR SELECT note FROM prod.orders; FETCH c INTO v;
		INSERT INTO orders VALUES (7, v.note); END $$`, "prod.orders"},
}

// Whatever a migration of dev does to reach prod is refused by what its
// transaction shows, and leaves nothing behind; an administrator applies the
// same.
func TestConfinedMigrationStaysInItsSchema_RealDB(t *testing.T) {
	onTargets(t, func(t *testing.T) {
		ct := newConfinedTarget(t)
		before := ct.state(t)
		for name, c := range outsideCases {
			if !writtenOnly[name] {
				if err := ct.reached(t, c.sql); err == nil || !strings.Contains(err.Error(), c.names) {
					t.Errorf("%s: what it touched reads as %v, want %s", name, err, c.names)
				}
			}
			err := ct.apply(c.sql, true)
			if err == nil || !strings.Contains(err.Error(), "stay in schema dev") {
				t.Errorf("%s: applied, or failed for another reason: %v", name, err)
			}
			if err != nil && strings.Contains(err.Error(), secretValue) {
				t.Errorf("%s: the refusal quotes a row: %v", name, err)
			}
			if now := ct.state(t); now != before {
				t.Fatalf("%s left something behind:\n%s\nbefore:\n%s", name, now, before)
			}
		}
		for _, sql := range []string{
			`SELECT query_to_xml('SELECT note FROM prod.orders', true, true, '')`,
			`CREATE TABLE sampled AS SELECT most_common_vals::text, histogram_bounds::text FROM pg_stats WHERE schemaname = 'prod'`,
		} {
			if err := ct.reached(t, sql); err == nil {
				t.Errorf("%s: what it read is not seen", sql)
			}
		}
		if err := ct.apply(outsideCases["a view"].sql, false); err != nil {
			t.Errorf("an administrator's: %v", err)
		}
	})
}

// What a migration left in its schema does not answer for the platform when the
// next one is checked: PostgreSQL takes an operator or a function that fits its
// arguments exactly from any schema of the search path before one of its own
// that needs a conversion. None of these could be made by a confined migration
// now; an administrator's could, and one of an earlier release.
func TestConfinedCheckIsNotAnsweredByTheSchema_RealDB(t *testing.T) {
	onTargets(t, func(t *testing.T) {
		for _, answers := range []string{
			`CREATE FUNCTION dev.no(name, name) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT false';
			CREATE OPERATOR dev.!~~ (LEFTARG = name, RIGHTARG = name, FUNCTION = dev.no)`,
			`CREATE FUNCTION dev.nothing(name, name) RETURNS text LANGUAGE sql IMMUTABLE AS 'SELECT NULL::text';
			CREATE OPERATOR dev.|| (LEFTARG = name, RIGHTARG = name, FUNCTION = dev.nothing);
			CREATE FUNCTION dev.unnest(text[]) RETURNS SETOF text LANGUAGE sql IMMUTABLE AS 'SELECT NULL::text WHERE false'`,
		} {
			ct := newConfinedTarget(t)
			if _, err := ct.db.Exec(answers); err != nil {
				t.Fatal(err)
			}
			before := ct.state(t)
			for name, c := range outsideCases {
				if !writtenOnly[name] {
					if err := ct.reached(t, c.sql); err == nil || !strings.Contains(err.Error(), c.names) {
						t.Errorf("%s: what it touched reads as %v, want %s", name, err, c.names)
					}
				}
				if err := ct.apply(c.sql, true); err == nil || !strings.Contains(err.Error(), "stay in schema dev") {
					t.Errorf("%s: applied, or failed for another reason: %v", name, err)
				}
				if now := ct.state(t); now != before {
					t.Fatalf("%s left something behind:\n%s\nbefore:\n%s", name, now, before)
				}
			}
		}
	})
}

// What the transaction does not show is refused by what a migration may be made
// of, and what only a superuser can do to PostgreSQL's own catalog by both.
func TestConfinedMigrationIsMadeOfWhatIsListed_RealDB(t *testing.T) {
	onTargets(t, func(t *testing.T) {
		ct := newConfinedTarget(t)
		if _, err := ct.db.Exec(`CREATE TEXT SEARCH CONFIGURATION prod.words (COPY = simple); CREATE COLLATION prod.c FROM "C"; DROP ROLE IF EXISTS confined_someone; CREATE ROLE confined_someone`); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = ct.db.Exec(`DROP OWNED BY confined_someone; DROP ROLE confined_someone`) })
		for name, sql := range map[string]string{
			"an operator that answers for the check": `CREATE FUNCTION no_nn(name, name) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$ SELECT false $$;
				CREATE OPERATOR !~~ (LEFTARG = name, RIGHTARG = name, FUNCTION = no_nn)`,
			"a session's settings":       `SET SESSION AUTHORIZATION DEFAULT; SET ROLE NONE`,
			"a role":                     `SET LOCAL ROLE confined_someone`,
			"text search":                `ALTER TEXT SEARCH CONFIGURATION prod.words ALTER MAPPING FOR word WITH simple`,
			"what others run":            `CREATE TABLE seen AS SELECT query FROM pg_stat_activity`,
			"a collation":                `DROP COLLATION prod.c`,
			"an operator elsewhere":      `CREATE FUNCTION f(int, int) RETURNS int LANGUAGE sql AS $$ SELECT 1 $$; CREATE OPERATOR prod.+++ (LEFTARG = int, RIGHTARG = int, FUNCTION = f)`,
			"a channel":                  `LISTEN x`,
			"another owner":              `CREATE TABLE mine (id int); ALTER TABLE mine OWNER TO confined_someone`,
			"the end of the transaction": "SELECT 1 AS é$x$; COMMIT; DELETE FROM orders; SELECT 1 AS é$x$",
			"a function of PostgreSQL's": `CREATE OR REPLACE FUNCTION pg_catalog.txid_status(bigint) RETURNS text LANGUAGE sql AS $$ SELECT 'x' $$`,
			"a view of the catalog":      `CREATE VIEW p AS SELECT * FROM pg_operator; UPDATE p SET oprcode = 0`,
		} {
			before := ct.state(t)
			if err := ct.apply(sql, true); err == nil || !(strings.Contains(err.Error(), "stay in schema dev") || strings.Contains(err.Error(), "COMMIT")) {
				t.Errorf("%s: applied, or failed for another reason: %v", name, err)
			}
			if now := ct.state(t); now != before {
				t.Fatalf("%s left something behind:\n%s\nbefore:\n%s", name, now, before)
			}
		}
		for sql, names := range map[string]string{
			`CREATE FUNCTION pg_catalog.confined_f() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$`: "pg_catalog.confined_f",
			`ALTER FUNCTION lower(text) COST 7`:                                                  "pg_catalog.lower",
			`REVOKE SELECT ON ALL TABLES IN SCHEMA prod FROM CURRENT_USER`:                       "prod.orders",
			`REVOKE USAGE ON SCHEMA prod FROM CURRENT_USER`:                                      "schema prod",
		} {
			if err := ct.reached(t, sql); err == nil || !strings.Contains(err.Error(), names) {
				t.Errorf("%s: what it touched reads as %v, want %s", sql, err, names)
			}
		}
		// A command that holds two is refused by the server, whatever read it as one.
		s, err := ct.c.session(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer s.Release()
		if err := s.Each(context.Background(), `SELECT 1 FROM begin atomic; DELETE FROM dev.orders`); err == nil || !strings.Contains(err.Error(), "multiple commands") {
			t.Errorf("two statements in one command: %v", err)
		}
	})
}

// A migration that stays in its schema applies, whatever it is made of.
func TestConfinedMigrationApplies_RealDB(t *testing.T) {
	onTargets(t, func(t *testing.T) {
		ct := newConfinedTarget(t)
		err := ct.apply(`CREATE TYPE state AS ENUM ('open'); ALTER TABLE orders ADD COLUMN s state DEFAULT 'open', ADD COLUMN mail public.citext, ADD COLUMN mails public.citext[];
			CREATE EXTENSION IF NOT EXISTS citext; CREATE VIEW same AS SELECT public.regexp_match(mail, 'a'::public.citext) AS m FROM orders;
			CREATE TABLE items (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, order_id int REFERENCES orders (id) DEFERRABLE INITIALLY DEFERRED, name text);
						CREATE INDEX ON items (lower(name)); CREATE VIEW named AS SELECT items.id, items.name, orders.s FROM items JOIN orders ON orders.id = items.order_id;
			CREATE FUNCTION touch() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$ BEGIN NEW.name := COALESCE(NEW.name, 'x'); RETURN NEW; END $$;
			CREATE TRIGGER t BEFORE INSERT ON items FOR EACH ROW EXECUTE FUNCTION touch();
			DO $$ BEGIN BEGIN INSERT INTO items (order_id) VALUES (1); RAISE EXCEPTION 'x'; EXCEPTION WHEN OTHERS THEN NULL; END; END $$;
			CREATE TABLE old (a int, b int); INSERT INTO old VALUES (1, 2); ANALYZE old; ALTER TABLE old DROP COLUMN b; ANALYZE items; COMMENT ON TABLE items IS 'lines'; CREATE TEMP TABLE t ON COMMIT DROP AS SELECT 1 AS n;
			INSERT INTO items (order_id, name) SELECT id, note FROM orders; INSERT INTO items (order_id) VALUES (2); INSERT INTO orders VALUES (2, 'later')`, true)
		if err != nil {
			t.Fatal(err)
		}
		var items int
		if err := ct.db.QueryRow(`SELECT count(*) FROM dev.items`).Scan(&items); err != nil || items != 2 {
			t.Errorf("%d items, %v", items, err)
		}
	})
}

// The trial and the way back are held to the schema too, and what the server
// says of a failure is passed on only when no row outside was read.
func TestConfinedTrialAndWayBack_RealDB(t *testing.T) {
	onTargets(t, func(t *testing.T) {
		ct := newConfinedTarget(t)
		ctx := context.Background()
		up, down := `CREATE TABLE a (id int)`, `DROP TABLE a; DELETE FROM prod.orders`
		m := Migration{Connection: "target", Schema: "dev", Version: 1, Name: "m", Up: up, Down: down, Transactional: true, Checksum: ChecksumOf(up, down, true)}
		o := ApplyOptions{Connection: "target", Schema: "dev", Actor: "dana@example.com", Confined: true}
		if _, err := ct.tk.Apply(ctx, o, []Migration{m}); err != nil {
			t.Fatal(err)
		}
		if _, err := ct.tk.Revert(ctx, o, []Migration{m}, 0); err == nil || !strings.Contains(err.Error(), "reaches prod.orders") {
			t.Errorf("taking it back: %v", err)
		}
		confined := func(m Migration) error {
			_, err := ct.tk.PlanConfined(ctx, "target", "dev", []Migration{m})
			return err
		}
		if err := confined(Migration{Version: 2, Up: outsideCases["a read"].sql, Transactional: true}); err == nil || !strings.Contains(err.Error(), "reaches prod.orders") {
			t.Errorf("the trial: %v", err)
		}
		alone := Migration{Version: 2, Up: `VACUUM prod.orders`}
		if err := confined(alone); err == nil || !strings.Contains(err.Error(), "outside a transaction") {
			t.Errorf("the trial of one outside a transaction: %v", err)
		}
		if _, err := ct.tk.PlanMigrations(ctx, "target", "dev", []Migration{alone}); err != nil {
			t.Errorf("an administrator's trial: %v", err)
		}
		told := func(sql string) string {
			err := confined(Migration{Version: 2, Up: sql, Transactional: true})
			if err == nil {
				t.Fatalf("%s did not fail", sql)
			}
			said := err.Error()
			if f := MigrationFailureOf(err); f != nil {
				said = strings.Join([]string{said, f.Text(), f.Message, f.Detail, f.Hint}, " ")
			}
			return said
		}
		if said := told(`DO $$ BEGIN RAISE EXCEPTION '%', (SELECT note FROM prod.orders WHERE id = 1); END $$`); strings.Contains(said, secretValue) || !strings.Contains(said, "reaches prod.orders") {
			t.Errorf("a failure that quotes a row of prod: %s", said)
		}
		if said := told(`ALTER TABLE orders ADD COLUMN x int REFERENCES nothing (id)`); !strings.Contains(said, `relation "nothing" does not exist`) {
			t.Errorf("a failure of its own: %s", said)
		}
	})
}
