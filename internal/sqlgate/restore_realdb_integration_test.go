//go:build integration

package sqlgate

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// storedExpressions are the expressions PostgreSQL keeps with a table and
// computes while a dump is restored: generated columns, indexes and checks.
const storedExpressions = `
	SELECT c.relname || '.' || a.attname, c.relname, pg_get_expr(d.adbin, d.adrelid)
	  FROM pg_attrdef d JOIN pg_attribute a ON a.attrelid = d.adrelid AND a.attnum = d.adnum
	  JOIN pg_class c ON c.oid = d.adrelid WHERE a.attgenerated <> '' AND c.relnamespace = 'public'::regnamespace
	UNION ALL
	SELECT i.indexrelid::regclass::text, c.relname, pg_get_expr(e.expr, i.indrelid)
	  FROM pg_index i JOIN pg_class c ON c.oid = i.indrelid, LATERAL (VALUES (i.indpred)) e(expr)
	 WHERE e.expr IS NOT NULL AND c.relnamespace = 'public'::regnamespace
	UNION ALL
	SELECT i.indexrelid::regclass::text, c.relname, pg_get_indexdef(i.indexrelid, k.n, false)
	  FROM pg_index i JOIN pg_class c ON c.oid = i.indrelid, LATERAL generate_series(1, i.indnkeyatts) k(n)
	 WHERE i.indkey[k.n - 1] = 0 AND c.relnamespace = 'public'::regnamespace
	UNION ALL
	SELECT o.conname, c.relname, pg_get_expr(o.conbin, o.conrelid)
	  FROM pg_constraint o JOIN pg_class c ON c.oid = o.conrelid
	 WHERE o.contype = 'c' AND c.relnamespace = 'public'::regnamespace`

// TestADumpCanBeRestored_RealDB computes each stored expression as pg_restore
// does, without a search path. A function that calls another one of the
// platform by its bare name is not found then, and the restore ends there.
func TestADumpCanBeRestored_RealDB(t *testing.T) {
	tx, err := testdb.New(t).BeginTx(t.Context(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	_, err = tx.ExecContext(t.Context(), `SELECT set_config('search_path', '', true)`)
	require.NoError(t, err)
	broken := func(table, expression string) error {
		_, err := tx.ExecContext(t.Context(), `SAVEPOINT one`)
		require.NoError(t, err)
		// One row, all of it empty, so that the expression runs on a table without rows.
		_, failed := tx.ExecContext(t.Context(), `SELECT `+expression+` FROM (VALUES (1)) one LEFT JOIN public.`+table+` ON false`)
		_, err = tx.ExecContext(t.Context(), `ROLLBACK TO SAVEPOINT one`)
		require.NoError(t, err)
		return failed
	}

	rows, err := tx.QueryContext(t.Context(), storedExpressions)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	type stored struct{ name, table, expression string }
	var all []stored
	for rows.Next() {
		var s stored
		require.NoError(t, rows.Scan(&s.name, &s.table, &s.expression))
		all = append(all, s)
	}
	require.NoError(t, rows.Err())
	require.NotEmpty(t, all)
	for _, s := range all {
		assert.NoError(t, broken(s.table, s.expression), "%s: write the function without calls to other functions of the platform, as in 000416", s.name)
	}

	// The rule finds the function that 000345 wrote.
	_, err = tx.ExecContext(t.Context(), `CREATE FUNCTION public.calls_by_name(t text) RETURNS text LANGUAGE sql IMMUTABLE AS 'SELECT public.fts_name_words(t)'`)
	require.NoError(t, err)
	assert.NoError(t, broken("scripts", "public.calls_by_name(name)"))
	_, err = tx.ExecContext(t.Context(), `SET LOCAL check_function_bodies = off; CREATE OR REPLACE FUNCTION public.calls_by_name(t text) RETURNS text LANGUAGE sql IMMUTABLE AS 'SELECT fts_name_words(t)'`)
	require.NoError(t, err)
	assert.ErrorContains(t, broken("scripts", "public.calls_by_name(name)"), "does not exist")
}
