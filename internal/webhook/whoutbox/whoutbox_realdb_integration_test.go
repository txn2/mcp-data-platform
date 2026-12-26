//go:build integration

package whoutbox

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/pgoutbox"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// asRole answers a statement as the connection's user would, on one session.
type asRole struct{ c *sql.Conn }

func (a asRole) Query(ctx context.Context, s postgres.Statement) (*postgres.Result, error) {
	var text string
	if err := a.c.QueryRowContext(ctx, s.SQL).Scan(&text); err != nil {
		return nil, err
	}
	return &postgres.Result{Rows: [][]any{{text}}}, nil
}

// TestList_RealDB (#3493): an outbox the template makes can be used and says
// what waits, a table that is not one and one the user has no right on say
// why, and a table of another schema the user cannot open is not named.
func TestList_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	up, _, err := pgoutbox.Template("shop", "outbox", []string{"orders"}, true)
	require.NoError(t, err)
	for _, q := range []string{
		`CREATE SCHEMA shop`, `CREATE SCHEMA hidden`, `SET search_path TO shop`, `CREATE TABLE orders (id int PRIMARY KEY)`, up,
		`INSERT INTO orders SELECT generate_series(1, 3)`,
		`CREATE TABLE locked (LIKE outbox INCLUDING ALL)`, `CREATE TABLE "Mixed" (LIKE outbox INCLUDING ALL)`,
		`CREATE TABLE hidden.outbox (LIKE outbox INCLUDING ALL)`,
		`DO $$ BEGIN CREATE ROLE whoutbox_reader; EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
		`GRANT USAGE ON SCHEMA shop TO whoutbox_reader`,
		`GRANT SELECT, DELETE ON shop.outbox, shop."Mixed" TO whoutbox_reader`, `GRANT SELECT ON shop.locked TO whoutbox_reader`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}
	conn, err := db.Conn(ctx)
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	_, err = conn.ExecContext(ctx, `SET ROLE whoutbox_reader`)
	require.NoError(t, err)
	defer func() { _, _ = conn.ExecContext(ctx, `RESET ROLE`) }()

	got, more, err := List(ctx, asRole{conn}, "shop")
	require.NoError(t, err)
	assert.False(t, more)
	by := map[string]Table{}
	for _, tb := range got {
		by[tb.Name] = tb
	}
	assert.True(t, by["shop.outbox"].Usable)
	require.NotNil(t, by["shop.outbox"].Waiting)
	assert.EqualValues(t, 3, by["shop.outbox"].Waiting.Rows)
	assert.NotNil(t, by["shop.outbox"].Waiting.Oldest)
	assert.Equal(t, whyColumns, by["shop.orders"].Why)
	assert.Equal(t, whyDelete, by["shop.locked"].Why)
	assert.Nil(t, by["shop.locked"].Waiting)
	assert.Equal(t, whyName, by["shop.Mixed"].Why)
	assert.NotContains(t, by, "hidden.outbox")
	assert.True(t, got[0].Outbox, "the outboxes come first")
}
