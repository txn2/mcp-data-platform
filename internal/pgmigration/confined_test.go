package pgmigration

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeTx is a migration's transaction: one table and one function of prod
// outside it, and touched is what PostgreSQL answers the migration reached.
// The statement that holds fails fails.
type fakeTx struct {
	pgx.Tx
	touched []string
	fails   string
	ran     []string
}

var errDown = errors.New("the connection is gone")

func (x *fakeTx) note(sql string, args ...any) error {
	said := []string{sql}
	for _, a := range args {
		if s, ok := a.(string); ok {
			said = append(said, s)
		}
	}
	sql = strings.Join(said, " ")
	x.ran = append(x.ran, sql)
	if x.fails != "" && strings.Contains(sql, x.fails) {
		return errDown
	}
	return nil
}

func (x *fakeTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, x.note(sql, args...)
}

func (x *fakeTx) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	return outsideRow{err: x.note(sql, args...)}
}

func (x *fakeTx) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	if err := x.note(sql, args...); err != nil {
		return nil, err
	}
	return &reachedRows{names: x.touched}, nil
}

func (x *fakeTx) Script(_ context.Context, sql string) error { return x.note("script: " + sql) }
func (x *fakeTx) Each(_ context.Context, sql string) error   { return x.note("each: " + sql) }

type outsideRow struct{ err error }

func (r outsideRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	return fill(dest, []uint32{1259, 1255}, []uint32{41, 42}, []string{"prod.orders", "prod.price"}, []int64{0, 0}, []bool{false, false})
}

// fill writes each value to the pointer a Scan has in its place.
func fill(dest []any, values ...any) error {
	if len(dest) != len(values) {
		return fmt.Errorf("the query reads %d columns, and the row has %d", len(dest), len(values))
	}
	for i, v := range values {
		at := reflect.ValueOf(dest[i])
		if at.Kind() != reflect.Pointer || at.Type().Elem() != reflect.TypeOf(v) {
			return fmt.Errorf("column %d is a %T, and is read into a %T", i, v, dest[i])
		}
		at.Elem().Set(reflect.ValueOf(v))
	}
	return nil
}

type reachedRows struct {
	pgx.Rows
	names []string
	at    int
}

func (*reachedRows) Close()       {}
func (*reachedRows) Err() error   { return nil }
func (r *reachedRows) Next() bool { r.at++; return r.at <= len(r.names) }
func (r *reachedRows) Scan(dest ...any) error {
	return fill(dest, r.names[r.at-1])
}

func TestConfinable(t *testing.T) {
	require.NoError(t, Confinable("dev", "CREATE TABLE a (id int)", true))
	err := Confinable("dev", "COPY a FROM PROGRAM 'id'", true)
	var outside *OutsideError
	require.ErrorAs(t, err, &outside)
	assert.Equal(t, "dev", outside.Schema)
	assert.Contains(t, err.Error(), "cannot be held to schema dev")
	assert.Contains(t, err.Error(), "an administrator applies this one")
}

// TestRunConfined: the platform's own statements run with PostgreSQL's path,
// the migration alone with its schema's, and the schema's path is left behind
// for what waits for the end of the transaction.
func TestRunConfined(t *testing.T) {
	x := &fakeTx{}
	require.NoError(t, RunConfined(context.Background(), x, "dev", "CREATE TABLE a (id int)"))
	path := ""
	for _, sql := range x.ran {
		switch {
		case strings.Contains(sql, "'search_path'"):
			path = sql[strings.LastIndex(sql, ")")+2:]
		case strings.HasPrefix(sql, "each: "), strings.HasPrefix(sql, "SET CONSTRAINTS"):
			assert.Equal(t, "dev, pg_temp", path, sql)
		case strings.Contains(sql, "pg_depend"):
			assert.Equal(t, OwnPath, path, "what the platform reads is not answered by the schema")
		}
	}
	assert.Equal(t, "dev, pg_temp", path)
}

func TestRunConfinedRefuses(t *testing.T) {
	ctx := context.Background()
	many := []string{"prod.a", "prod.b", "prod.c", "prod.d", "prod.e", "prod.f", "prod.g"}
	for name, c := range map[string]struct {
		sql     string
		touched []string
		says    string
		runs    bool
	}{
		"what cannot be read from the transaction": {"ALTER SYSTEM SET work_mem = '1MB'", nil, "cannot be held to schema dev", false},
		"a name outside, before it runs":           {"UPDATE Prod.Orders SET id = 2", nil, "reaches prod.orders, which is not in schema dev", false},
		"what the transaction shows":               {"CREATE TABLE a (id int)", []string{"prod.orders"}, "reaches prod.orders, which is not in schema dev", true},
		"more than it names":                       {"CREATE TABLE a (id int)", many, "prod.e and 2 more", true},
	} {
		x := &fakeTx{touched: c.touched}
		err := RunConfined(ctx, x, "dev", c.sql)
		var outside *OutsideError
		require.ErrorAs(t, err, &outside, name)
		assert.Contains(t, err.Error(), c.says, name)
		assert.Equal(t, c.runs, strings.Contains(strings.Join(x.ran, "\n"), "each: "), name)
	}
}

// TestRunConfinedFails: a statement of the platform's that fails stops it, and
// what a migration's own failure says is passed on only when it reached
// nothing outside.
func TestRunConfinedFails(t *testing.T) {
	ctx := context.Background()
	for _, fails := range []string{OwnPath, "pg_available_extension_versions", "SAVEPOINT confined", "dev, pg_temp", "standard_conforming_strings", "each: ", "SET CONSTRAINTS", "pg_depend d ON", "SAVEPOINT reached", "pg_logical_emit_message", "ROLLBACK TO SAVEPOINT reached"} {
		require.ErrorIs(t, RunConfined(ctx, &fakeTx{fails: fails}, "dev", "CREATE TABLE a (id int)"), errDown, fails)
	}

	x := &fakeTx{fails: "each: ", touched: []string{"prod.orders"}}
	err := RunConfined(ctx, x, "dev", "CREATE TABLE a (id int)")
	require.NotErrorIs(t, err, errDown, "what the server said of a row outside is not passed on")
	assert.Contains(t, err.Error(), "reaches prod.orders")
	assert.Contains(t, x.ran, "ROLLBACK TO SAVEPOINT confined")
}

func TestScript(t *testing.T) {
	x := &fakeTx{}
	require.NoError(t, Script(context.Background(), x, "SELECT 1"))
	assert.Equal(t, []string{"script: SELECT 1"}, x.ran)
}
