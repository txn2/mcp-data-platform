//go:build integration

package pgmigration

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestRunConfined_RealDB: a migration of dev that stays there commits; one that
// reads or changes prod is refused with nothing of it kept, by its text or by
// what its transaction shows, and not by a schema that answers for the
// catalog. The toolkit's tests hold every way in; this holds the two readings
// to PostgreSQL where they are written (#3753).
func TestRunConfined_RealDB(t *testing.T) {
	ctx := context.Background()
	_, dsn := testdb.NewWithDSN(t)
	conn, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(ctx) })
	_, err = conn.Exec(ctx, `CREATE SCHEMA prod; CREATE SCHEMA dev;
		CREATE TABLE prod.orders (id int PRIMARY KEY, note text); INSERT INTO prod.orders VALUES (1, 'theirs');
		CREATE FUNCTION prod.take() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN UPDATE prod.orders SET note = NEW.note; RETURN NEW; END';
		CREATE TABLE dev.orders (id int, note text);
		CREATE TRIGGER take AFTER INSERT ON dev.orders FOR EACH ROW EXECUTE FUNCTION prod.take()`)
	require.NoError(t, err)

	run := func(sql string) error {
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback(ctx) }()
		if err := RunConfined(ctx, tx, "dev", sql); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	note := func() (out string) {
		require.NoError(t, conn.QueryRow(ctx, `SELECT note FROM prod.orders`).Scan(&out))
		return out
	}

	require.NoError(t, run(`CREATE TABLE parts (id int PRIMARY KEY, note text); INSERT INTO parts VALUES (1, 'x');
		CREATE FUNCTION twice(int) RETURNS int LANGUAGE sql AS $$ SELECT $1 * 2 $$; UPDATE parts SET id = twice(id)`))
	var id int
	require.NoError(t, conn.QueryRow(ctx, `SELECT id FROM dev.parts`).Scan(&id))
	assert.Equal(t, 2, id)

	for name, sql := range map[string]string{
		"its text names prod":                `UPDATE prod.orders SET note = 'mine'`,
		"a trigger that was there writes it": `INSERT INTO orders VALUES (1, 'mine')`,
		"with a function that answers for the catalog": `CREATE FUNCTION txid_current() RETURNS bigint LANGUAGE sql AS $$ SELECT 0::bigint $$;
			INSERT INTO orders VALUES (1, 'mine')`,
	} {
		var outside *OutsideError
		require.ErrorAs(t, run(sql), &outside, name)
		assert.Contains(t, outside.Error(), "prod.", name)
		assert.Equal(t, "theirs", note(), name)
	}
	var made int
	require.NoError(t, conn.QueryRow(ctx, `SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'dev' AND p.proname = 'txid_current'`).Scan(&made))
	assert.Zero(t, made, "nothing of a refused migration is kept")
}

// TestAnEndedBlockIsStillSeen_RealDB: a block with an exception handler writes
// with a number of its own, the last one here, and holds no lock on it once it
// has ended. Its row is found, and the reading leaves nothing behind.
func TestAnEndedBlockIsStillSeen_RealDB(t *testing.T) {
	ctx := context.Background()
	_, dsn := testdb.NewWithDSN(t)
	conn, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(ctx) })
	_, err = conn.Exec(ctx, `CREATE SCHEMA prod; CREATE SCHEMA dev; CREATE FUNCTION prod.price(int) RETURNS int LANGUAGE sql AS 'SELECT $1'`)
	require.NoError(t, err)
	held := func(sql string) error {
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback(ctx) }()
		return OwnStatement(ctx, tx, "dev", func() error {
			f, err := NewFence(ctx, tx, "dev")
			require.NoError(t, err)
			return f.Held(ctx, tx, sql)
		})
	}
	block := func(does string) string {
		return `DO $$ BEGIN CREATE TABLE IF NOT EXISTS a (id int); BEGIN ` + does + `; EXCEPTION WHEN division_by_zero THEN NULL; END; END $$`
	}
	require.NoError(t, held(block(`CREATE TABLE b (id int)`)))
	var outside *OutsideError
	require.ErrorAs(t, held(block(`CREATE OR REPLACE FUNCTION prod.price(int) RETURNS int LANGUAGE sql AS 'SELECT 0'`)), &outside)
	assert.Contains(t, outside.Error(), "prod.price")
}

// TestNear_RealDB: PostgreSQL is asked about the numbers the transaction and
// its blocks wrote with, and about no other, wherever the server's counter
// stands. Past the middle of the 32 bits a row shows, one as old as the server
// looks newer than the transaction, and to ask about it is an error: every
// owner's release failed there. These are given numbers; the whole check was
// also run on a server whose counter was moved to three thousand million.
func TestNear_RealDB(t *testing.T) {
	ctx := context.Background()
	_, dsn := testdb.NewWithDSN(t)
	conn, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(ctx) })
	const round = int64(1) << 32
	for name, c := range map[string]struct {
		top, last int64
		shown     []string
		near      []string
	}{
		"early":                     {1000, 3, []string{"1", "2", "731", "999", "1000", "1003", "1004"}, []string{"1000", "1003"}},
		"past the middle":           {5*round + 3_000_000_000, 3, []string{"1", "2", "531", "731", "2999999999", "3000000000", "3000000003", "3000000004"}, []string{"3000000000", "3000000003"}},
		"over the end of a round":   {6*round - 2, 6, []string{"1", "2", "3", "4", "5", "4294967293", "4294967294", "4294967295"}, []string{"3", "4", "4294967294", "4294967295"}},
		"nothing but the first one": {5*round + 3_000_000_000, 0, []string{"531", "3000000000", "3000000001"}, []string{"3000000000"}},
	} {
		rows, err := conn.Query(ctx, `WITH mine AS (SELECT $1::int8 AS top, $2::int8 AS last)
			SELECT r.xmin::text FROM (SELECT x::xid AS xmin FROM unnest($3::text[]) AS x) r WHERE `+near("r")+` ORDER BY 1`, c.top, c.last, c.shown)
		require.NoError(t, err, name)
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		require.NoError(t, err, name)
		assert.ElementsMatch(t, c.near, got, name)
	}
}
