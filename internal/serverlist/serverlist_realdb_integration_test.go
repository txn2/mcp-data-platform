//go:build integration

package serverlist

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestTheServersThatRunAreCounted_RealDB(t *testing.T) {
	ctx, db := context.Background(), testdb.New(t)
	_, err := db.ExecContext(ctx, `INSERT INTO portal_servers (id, seen_at) VALUES ('gone', NOW() - INTERVAL '10 minutes'), ('old', NOW() - INTERVAL '2 days')`)
	require.NoError(t, err)
	stopA, stopB := Start(ctx, db, "a"), Start(ctx, db, "b")
	assert.Eventually(t, func() bool { n, err := Count(ctx, db); return err == nil && n == 2 }, 5*time.Second, 10*time.Millisecond)
	stopA()
	n, err := Count(ctx, db)
	require.NoError(t, err)
	assert.Equal(t, 1, n, "one that stops says so")
	stopB()
	var left int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM portal_servers`).Scan(&left))
	assert.Equal(t, 1, left, "one that stopped without a word is forgotten after a day")
}
