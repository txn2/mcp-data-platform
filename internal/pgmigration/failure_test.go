package pgmigration

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFailureText(t *testing.T) {
	none, two := []string{}, []string{"citext", "pg_trgm"}
	for name, tc := range map[string]struct {
		f    Failure
		want string
	}{
		"a statement": {
			Failure{
				Migration: 4, Statement: 2, Statements: 3, SQLState: "42703", Condition: "undefined_column",
				Message: `column "shipped_at" does not exist`, Hint: "Perhaps ship_date.", SQL: "CREATE VIEW v AS",
			},
			"migration 4 failed: statement 2 of 3 (42703, undefined_column)\ncolumn \"shipped_at\" does not exist\n" +
				"HINT: Perhaps ship_date.\nCREATE VIEW v AS",
		},
		"the commit": {
			Failure{Migration: 4, SQLState: "23505", Message: "duplicate key", Detail: "Key (id)=(1) already exists."},
			"migration 4 failed (23505)\nduplicate key\nDETAIL: Key (id)=(1) already exists.",
		},
		"missing extensions": {
			Failure{Migration: 1, SQLState: "42704", Message: "no type", MissingExtensions: &two, connection: "orders-db"},
			"migration 1 failed (42704)\nno type\nExtensions orders-db has and the test database does not: citext, pg_trgm",
		},
		"no missing extension": {
			Failure{Migration: 1, SQLState: "42704", Message: "no type", MissingExtensions: &none, connection: "orders-db"},
			"migration 1 failed (42704)\nno type\nExtensions orders-db has and the test database does not: none",
		},
	} {
		assert.Equal(t, tc.want, tc.f.Text(), name)
	}
}

func TestLocate(t *testing.T) {
	const script = "-- first\nCREATE TABLE a (id int);\nCREATE VIEW v AS\n  SELECT nope FROM a"
	for name, tc := range map[string]struct {
		sql      string
		done     int
		position int32
		want     Failure
	}{
		"after one ran":                  {script, 1, 0, Failure{Statement: 2, Statements: 2, SQL: "CREATE VIEW v AS"}},
		"none ran, and the server says":  {script, 0, 40, Failure{Statement: 2, Statements: 2, SQL: "CREATE VIEW v AS"}},
		"none ran, and it does not":      {script, 0, 0, Failure{Statement: 1, Statements: 2, SQL: "CREATE TABLE a (id int)"}},
		"more ran than the script holds": {script, 2, 0, Failure{}},
		"a password on a later line":     {"CREATE ROLE r PASSWORD\n'hunter2'", 0, 0, Failure{Statement: 1, Statements: 1, SQL: "CREATE ROLE r PASSWORD"}},
		"a password on the first line":   {"CREATE ROLE r PASSWORD 'hunter2'", 0, 0, Failure{Statement: 1, Statements: 1, SQL: "CREATE ROLE r PASSWORD '[REDACTED]'"}},
	} {
		var f Failure
		f.Locate(tc.sql, tc.done, tc.position)
		assert.Equal(t, tc.want, f, name)
	}
	long := statementLine("SELECT '" + strings.Repeat("é", maxStatementLine) + "'")
	assert.Len(t, []rune(long), maxStatementLine+len("..."))
	whole := strings.Repeat("é", maxStatementLine)
	assert.Equal(t, whole, statementLine(whole), "a line as long as is shown is not cut")
}

// installed is a database holding the extensions named; err fails the read
// and scanErr a row of it.
type installed struct {
	names        []string
	err, scanErr error
}

func (d installed) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return &nameRows{names: d.names, scanErr: d.scanErr}, d.err
}

type nameRows struct {
	pgx.Rows
	names   []string
	scanErr error
	at      int
}

func (r *nameRows) Next() bool { r.at++; return r.at <= len(r.names) }
func (*nameRows) Close()       {}
func (*nameRows) Err() error   { return nil }

func (r *nameRows) Scan(dest ...any) error {
	name, ok := dest[0].(*string)
	if !ok {
		return errors.New("not a name")
	}
	*name = r.names[r.at-1]
	return r.scanErr
}

func TestCompareExtensions(t *testing.T) {
	ctx := context.Background()
	compare := func(state string, database, test installed) *Failure {
		f := &Failure{SQLState: state}
		f.CompareExtensions(ctx, "shop", database, test)
		return f
	}
	both := installed{names: []string{"citext", "plpgsql"}}
	f := compare("42704", both, installed{names: []string{"plpgsql"}})
	require.NotNil(t, f.MissingExtensions)
	assert.Equal(t, []string{"citext"}, *f.MissingExtensions)
	assert.Contains(t, f.Text(), "Extensions shop has and the test database does not: citext")

	f = compare("42P01", both, both)
	require.NotNil(t, f.MissingExtensions)
	assert.Equal(t, []string{}, *f.MissingExtensions, "none is an answer, not a missing one")

	down, broken := installed{err: errors.New("down")}, installed{names: []string{"citext"}, scanErr: errors.New("broken")}
	for _, pair := range [][2]installed{{down, both}, {both, down}, {broken, both}} {
		assert.Nil(t, compare("3F000", pair[0], pair[1]).MissingExtensions)
	}
	assert.Nil(t, compare("23505", both, installed{}).MissingExtensions, "no object was missing")
	var none *Failure
	none.CompareExtensions(ctx, "shop", both, both)
}

// TestResult: the first block and the envelope hold the summary alone; the
// server's words are in the second block and beside the envelope.
func TestResult(t *testing.T) {
	res, err := Result(errors.New("migration 4: SQLSTATE 23505"), &Failure{Migration: 4, SQLState: "23505", Message: "duplicate", Detail: "marker3180"})
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Len(t, res.Content, 2)
	first, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	second, ok := res.Content[1].(*mcp.TextContent)
	require.True(t, ok)
	assert.Equal(t, "migration 4: SQLSTATE 23505 (code: tool_error)", first.Text)
	assert.Contains(t, second.Text, "marker3180")

	raw, ok := res.StructuredContent.(json.RawMessage)
	require.True(t, ok)
	var parts map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &parts))
	assert.NotContains(t, string(parts["error"]), "marker3180")
	assert.Contains(t, string(parts["failure"]), "marker3180")
}
