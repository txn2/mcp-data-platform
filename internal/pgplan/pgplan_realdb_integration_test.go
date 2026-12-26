//go:build integration

package pgplan

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestPlan_RealDB: a try tells what is new from what is changed and what is
// gone, with a removed column's name, and lists a new table once.
func TestPlan_RealDB(t *testing.T) {
	ctx := context.Background()
	_, dsn := testdb.NewWithDSN(t)
	conn, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(ctx) })
	exec := func(q Querier, sql string) {
		t.Helper()
		rows, err := q.Query(ctx, sql, pgx.QueryExecModeSimpleProtocol)
		require.NoError(t, err)
		rows.Close()
		require.NoError(t, rows.Err())
	}
	exec(conn, `CREATE SCHEMA shop;
		CREATE TABLE shop.orders (id bigint PRIMARY KEY, note_old text, total int, CONSTRAINT total_ok CHECK (total > 0));
		CREATE INDEX orders_total_idx ON shop.orders (total);
		CREATE TABLE shop.gone (id bigint PRIMARY KEY, note text);
		CREATE FUNCTION shop.f(int) RETURNS int LANGUAGE sql AS 'SELECT $1';
		CREATE FUNCTION shop.g() RETURNS int LANGUAGE sql AS 'SELECT 1'`)
	other, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = other.Close(ctx) })

	tx, err := conn.Begin(ctx)
	require.NoError(t, err)
	exec(tx, `ALTER TABLE shop.orders ADD COLUMN delivery_day date NOT NULL DEFAULT now(), DROP COLUMN note_old, DROP CONSTRAINT total_ok,
			ADD CONSTRAINT delivery_day_ok CHECK (delivery_day > '2020-01-01');
		ALTER TABLE shop.orders ALTER COLUMN total TYPE bigint;
		CREATE TABLE shop.deliveries (id bigint PRIMARY KEY, order_id bigint REFERENCES shop.orders (id));
		CREATE INDEX deliveries_order_idx ON shop.deliveries (order_id);
		CREATE VIEW shop.open AS SELECT id FROM shop.orders;
		CREATE TABLE shop.brief (id int); DROP TABLE shop.brief;
		DROP TABLE shop.gone; DROP FUNCTION shop.g();
		CREATE OR REPLACE FUNCTION shop.f(int) RETURNS int LANGUAGE sql AS 'SELECT $1 + 1';
		DO $$ BEGIN CREATE TABLE shop.tried (id int); EXCEPTION WHEN duplicate_table THEN NULL; END $$`)
	exec(other, `CREATE TABLE shop.of_another (id int)`)
	read, err := Read(ctx, tx)
	require.NoError(t, err)
	require.NoError(t, tx.Rollback(ctx))
	got, err := Settle(ctx, conn, read)
	require.NoError(t, err)

	type seen struct{ Kind, Table, Name, Change, Definition string }
	out := []seen{}
	for _, o := range got {
		assert.Equal(t, "shop", o.Schema)
		out = append(out, seen{o.Kind, o.Table, o.Name, o.Change, o.Definition})
	}
	assert.ElementsMatch(t, []seen{
		{"table", "", "deliveries", New, ""},
		{"table", "", "tried", New, ""},
		{"function", "", "f(integer)", Changed, ""},
		{"function", "", "g()", Removed, ""},
		{"table", "", "gone", Removed, ""},
		{"view", "", "open", New, ""},
		{"table", "", "orders", Changed, ""},
		{"column", "orders", "delivery_day", New, "date NOT NULL"},
		{"column", "orders", "note_old", Removed, ""},
		{"column", "orders", "total", Changed, "bigint"},
		{"constraint", "orders", "delivery_day_ok", New, "CHECK ((delivery_day > '2020-01-01'::date))"},
		{"constraint", "orders", "total_ok", Removed, ""},
		{"index", "orders", "orders_total_idx", Changed, ""},
	}, out)

	// Nothing written is nothing to tell.
	tx, err = conn.Begin(ctx)
	require.NoError(t, err)
	read, err = Read(ctx, tx)
	require.NoError(t, err)
	require.NoError(t, tx.Rollback(ctx))
	got, err = Settle(ctx, conn, read)
	require.NoError(t, err)
	assert.Equal(t, []Object{}, got)
}
