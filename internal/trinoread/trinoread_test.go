package trinoread

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheck(t *testing.T) {
	const pass = "SELECT * FROM TABLE(crm.system.query(query => "
	cases := []struct {
		name string
		sql  string
		want string // part of the refusal, empty for a query that only reads
	}{
		{"select", "SELECT name FROM stores WHERE id = :store_id", ""},
		{"with", "WITH s AS (SELECT 1 x) SELECT * FROM s", ""},
		{"values", "VALUES (1), (2)", ""},
		{"table", "TABLE stores", ""},
		{"parentheses", "((SELECT 1) UNION (SELECT 2))", ""},
		{"show", "SHOW TABLES", ""},
		{"explain", "EXPLAIN (TYPE LOGICAL) SELECT 1", ""},
		{"comment first", "-- the store\n/* and more */ SELECT 1", ""},
		{"semicolon at the end", "SELECT 1 ; ", ""},
		{"word in a string", "SELECT 'delete from t; drop table t'", ""},
		{"word as a name", `SELECT "delete", update_time FROM t`, ""},
		{"routine", "WITH FUNCTION f() RETURNS int BEGIN DECLARE x int; RETURN x; END SELECT f()", ""},
		{"column called query", "SELECT t.query FROM t WHERE t.query = 'x'", ""},
		{"empty", "  -- nothing\n", "empty"},
		{"delete", "DELETE FROM stores", "only a single read-only statement"},
		{"insert", "insert into stores select 1", "only a single read-only statement"},
		{"create", "CREATE TABLE x AS SELECT 1", "only a single read-only statement"},
		{"call", "CALL system.runtime.kill_query('x')", "only a single read-only statement"},
		{"behind a comment", "/* SELECT */ DROP TABLE stores", "only a single read-only statement"},
		{"in parentheses", "(DELETE FROM stores)", "only a single read-only statement"},
		{"second statement", "SELECT 1; DELETE FROM stores", "only a single read-only statement"},
		{"explain analyze", "EXPLAIN ANALYZE DELETE FROM stores", "only a single read-only statement"},
		{"explain explain analyze", "EXPLAIN EXPLAIN (TYPE IO) ANALYZE SELECT 1", "only a single read-only statement"},
		{"open string", "SELECT 'x", "is not closed"},
		{"open comment", "SELECT 1 /* x", "is not closed"},
		{"handed on", pass + "'SELECT id FROM notes'))", ""},
		{"handed on by place", "SELECT * FROM TABLE(crm.system.query('SELECT id FROM notes'))", ""},
		{"handed on with a quote", pass + "'SELECT ''x'' AS a'))", ""},
		{"handed on without a text", "SELECT * FROM TABLE(m.system.query(database => 'a', filter => '{}'))", ""},
		{"a search", "SELECT * FROM TABLE(es.system.raw_query(schema => 's', index => 'i', query => '{\"query\":{}}'))", ""},
		{"handed on, changes", pass + "'DELETE FROM notes'))", "passed on to another database"},
		{"handed on, changes inside", pass + "'WITH d AS (DELETE FROM notes RETURNING id) SELECT * FROM d'))", "passed on to another database"},
		{"handed on, writes a file", pass + "'SELECT 1 INTO OUTFILE ''x'''))", "passed on to another database"},
		{"handed on, several", pass + "'SELECT 1; SELECT 2'))", "passed on to another database"},
		{"handed on, put together", pass + "'SELECT ' || 'x'))", "passed on to another database"},
		{"handed on, a value", pass + ":sql))", "passed on to another database"},
		{"handed on, quoted names", `SELECT * FROM TABLE(crm."system"."QUERY"("query" => 'DELETE FROM n'))`, "passed on to another database"},
		{"handed on, other escapes", pass + `'SELECT ''\'''' '))`, "passed on to another database"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			err := Check(tt.sql)
			if tt.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.want)
			assert.True(t, IsNotRead(err))
		})
	}
}

func TestStatementLeavesOutTheLastSemicolon(t *testing.T) {
	got, err := Statement("SELECT ';' ;; ")
	require.NoError(t, err)
	assert.Equal(t, "SELECT ';' ", got)
}

func TestNamesAndFill(t *testing.T) {
	const sql = "SELECT ':a' /* :b */ -- :c\n, \":d\", :id, :id64, :id, TIMESTAMP '2024-01-01 00:00:00'"
	names, err := Names(sql)
	require.NoError(t, err)
	assert.Equal(t, []string{"id", "id64"}, names)

	got, err := Fill(sql, map[string]string{"id": "'x'", "id64": "8"})
	require.NoError(t, err)
	assert.Equal(t, "SELECT ':a' /* :b */ -- :c\n, \":d\", 'x', 8, 'x', TIMESTAMP '2024-01-01 00:00:00'", got)

	_, err = Fill("SELECT :missing", nil)
	assert.ErrorContains(t, err, `unresolved placeholder ":missing"`)
}

// TestSplitLosesNothing: put together again, the tokens are the query.
func TestSplitLosesNothing(t *testing.T) {
	for _, sql := range []string{"", "SELECT 'a''b' -- x", `"q""r" :n`, "/* */ `x`", "\xff:é :", "a-b--c\r\nd/e*f"} {
		tokens, err := split(sql)
		require.NoError(t, err)
		var joined strings.Builder
		for _, tok := range tokens {
			_, _ = joined.WriteString(tok.text)
		}
		assert.Equal(t, sql, joined.String())
	}
}
