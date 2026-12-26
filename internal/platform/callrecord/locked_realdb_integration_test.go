//go:build integration

package callrecord

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// Many people decide at once over a small pool: each decision still finds a
// connection for its own statements.
func TestLocked_RealDB_ManyDecisionsOverASmallPool(t *testing.T) {
	db := testdb.New(t)
	db.SetMaxOpenConns(4)
	s := NewPostgresStore(db, Config{})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var g errgroup.Group
	made := make(chan struct{}, 20)
	for range 20 {
		g.Go(func() error {
			return s.Locked(ctx, "one", func() error {
				made <- struct{}{}
				_, err := db.ExecContext(ctx, `SELECT pg_sleep(0.01)`)
				return err
			})
		})
	}
	require.NoError(t, g.Wait())
	assert.Len(t, made, 20)

	stopped, stop := context.WithCancel(t.Context())
	stop()
	s.deciding <- struct{}{}
	require.ErrorIs(t, s.Locked(stopped, "one", func() error { return nil }), context.Canceled, "one who left does not wait")
}
